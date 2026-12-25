use crate::globs::build_globset;
use crate::pb::{
    self, CheckComplete, CheckRequest, EngineResponse, Finding, RuleStatus,
    engine_response::Payload, rule::Spec, rule_status::Status,
};
use crate::typescript_imports;
use crate::walk::{self, Sources, read_text};
use globset::GlobSet;
use petgraph::graph::{DiGraph, NodeIndex};
use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::time::Instant;
use tree_sitter::Parser;

/// A single directed edge: `from` package imports `to` package.
#[derive(Debug, Clone)]
#[allow(dead_code)]
struct Import {
    from_file: String,
    from_pkg: String,
    to_pkg: String,
}

/// Build an import graph from project files and evaluate import_graph rules.
/// Handles both Go (`scope.language = "go"` or unset) and TypeScript
/// (`scope.language = "typescript"`) rules.
pub fn handle_import_graph_check(req: &CheckRequest) -> Vec<EngineResponse> {
    let start = Instant::now();
    let project = match PathBuf::from(&req.project_path).canonicalize() {
        Ok(p) => p,
        Err(e) => {
            return vec![EngineResponse {
                payload: Some(Payload::Error(pb::EngineError {
                    message: format!("invalid project_path: {e}"),
                    code: "INVALID_PROJECT_PATH".to_string(),
                })),
            }];
        }
    };

    // Collect import_graph rules.
    let ig_rules: Vec<_> = req
        .rules
        .iter()
        .filter(|r| matches!(&r.spec, Some(Spec::ImportGraph(_))))
        .collect();

    if ig_rules.is_empty() {
        return vec![];
    }

    // Partition rules by language.
    let (ts_rules, go_rules): (Vec<&pb::Rule>, Vec<&pb::Rule>) =
        ig_rules.iter().copied().partition(|r| {
            r.scope
                .as_ref()
                .map(|s| s.language.to_lowercase() == "typescript")
                .unwrap_or(false)
        });

    // Build import maps lazily — only if the language has rules.
    let mut go_sources = Sources::default();
    let mut go_pkg_imports = HashMap::new();
    if !go_rules.is_empty() {
        go_sources = collect_go_files(&project, &req.target_files);
        go_pkg_imports = build_pkg_imports_go(&project, &mut go_sources);
    }
    let mut ts_sources = Sources::default();
    let mut ts_pkg_imports = HashMap::new();
    if !ts_rules.is_empty() {
        ts_sources = typescript_imports::collect_ts_files(&project, &req.target_files);
        ts_pkg_imports = build_pkg_imports_ts(&project, &mut ts_sources);
    }
    let files_checked = go_sources.files.len().max(ts_sources.files.len()) as u32;
    let mut files_analysed = go_sources.analysed();
    files_analysed.extend(ts_sources.analysed());

    let mut responses: Vec<EngineResponse> = Vec::new();
    let mut rule_statuses: Vec<RuleStatus> = Vec::new();
    let mut findings_total: u32 = 0;
    let mut findings_error: u32 = 0;
    let mut findings_warning: u32 = 0;

    // Evaluate Go rules.
    for rule in &go_rules {
        let (status, mut rule_findings) =
            evaluate_rule(rule, &go_pkg_imports, &req.project_path, false);
        findings_total += rule_findings.len() as u32;
        for f in &rule_findings {
            if let Some(Payload::Finding(finding)) = &f.payload {
                match finding.severity {
                    s if s == pb::Severity::Error as i32 => findings_error += 1,
                    s if s == pb::Severity::Warning as i32 => findings_warning += 1,
                    _ => {}
                }
            }
        }
        responses.append(&mut rule_findings);
        rule_statuses.push(status);
    }

    // Evaluate TypeScript rules.
    for rule in &ts_rules {
        let (status, mut rule_findings) =
            evaluate_rule(rule, &ts_pkg_imports, &req.project_path, true);
        findings_total += rule_findings.len() as u32;
        for f in &rule_findings {
            if let Some(Payload::Finding(finding)) = &f.payload {
                match finding.severity {
                    s if s == pb::Severity::Error as i32 => findings_error += 1,
                    s if s == pb::Severity::Warning as i32 => findings_warning += 1,
                    _ => {}
                }
            }
        }
        responses.append(&mut rule_findings);
        rule_statuses.push(status);
    }

    let duration_ms = start.elapsed().as_secs_f64() * 1000.0;

    responses.push(EngineResponse {
        payload: Some(Payload::CheckComplete(CheckComplete {
            files_checked,
            rules_evaluated: ig_rules.len() as u32,
            findings_total,
            findings_error,
            findings_warning,
            findings_info: 0,
            duration_ms,
            rule_statuses,
            files_analysed,
        })),
    });

    responses
}

/// Evaluate a single import_graph rule against a package import map.
/// Returns how the rule ran, and its findings. A pattern that does not compile
/// makes the rule invalid: leaving it out would allow what it forbids.
///
/// `is_ts` controls how package paths are relativised:
/// - Go: strip the Go module prefix (e.g. `github.com/diktahq/verikt/internal/cli` → `internal/cli`)
/// - TypeScript: paths are already project-relative (e.g. `src/domain`)
fn evaluate_rule(
    rule: &pb::Rule,
    pkg_imports: &HashMap<String, Vec<(String, String)>>,
    project_path: &str,
    is_ts: bool,
) -> (RuleStatus, Vec<EngineResponse>) {
    let status = |status: Status, error: String| RuleStatus {
        rule_id: rule.id.clone(),
        status: status.into(),
        error,
    };
    let spec = match &rule.spec {
        Some(Spec::ImportGraph(s)) => s,
        _ => return (status(Status::Invalid, "no import rule".into()), vec![]),
    };
    let compiled = compile_glob(&spec.package_pattern).and_then(|package| {
        let forbidden: Result<Vec<_>, _> = spec.forbidden.iter().map(compile_glob).collect();
        let allowed: Result<Vec<_>, _> = spec.allowed_only.iter().map(compile_glob).collect();
        Ok((package, forbidden?, allowed?))
    });
    let (pkg_glob, forbidden_globs, allowed_globs) = match compiled {
        Ok(globs) => globs,
        Err(e) => return (status(Status::Invalid, e), vec![]),
    };

    // Stale means that the pattern matches no package, not that it found nothing.
    let mut package_seen = false;
    let mut findings = Vec::new();

    for (pkg, pkg_imp_list) in pkg_imports {
        let pkg_rel = if is_ts {
            pkg.clone()
        } else {
            strip_module_prefix(pkg, project_path)
        };

        if !pkg_glob.is_match(&pkg_rel) {
            continue;
        }
        package_seen = true;

        for (from_file, to_pkg) in pkg_imp_list {
            let to_rel = if is_ts {
                to_pkg.clone()
            } else {
                strip_module_prefix(to_pkg, project_path)
            };

            // Check forbidden patterns.
            let is_forbidden = forbidden_globs.iter().any(|g| g.is_match(&to_rel));
            if is_forbidden {
                // allowed_only lists alternatives: matching any one of them permits the
                // import. `all` rejected an import that matched one allowed pattern but
                // not another, and contradicted the `any` used further down this file.
                let is_allowed =
                    !allowed_globs.is_empty() && allowed_globs.iter().any(|g| g.is_match(&to_rel));
                if !is_allowed {
                    findings.push(EngineResponse {
                        payload: Some(Payload::Finding(Finding {
                            rule_id: rule.id.clone(),
                            severity: rule.severity,
                            file: from_file.clone(),
                            line: 0,
                            column: 0,
                            message: format!("{} must not import {}", pkg_rel, to_rel),
                            r#match: format!("import \"{}\"", to_pkg),
                            engine: "import_graph".to_string(),
                        })),
                    });
                }
            }

            // Check allowed_only — any internal import not in the list is a violation.
            if !allowed_globs.is_empty() {
                let is_internal = if is_ts {
                    typescript_imports::is_internal_ts_import(to_pkg)
                } else {
                    to_pkg.contains(&extract_module_root(project_path))
                };

                if is_internal {
                    let is_allowed = allowed_globs.iter().any(|g| g.is_match(&to_rel));
                    if !is_allowed && !is_forbidden {
                        findings.push(EngineResponse {
                            payload: Some(Payload::Finding(Finding {
                                rule_id: rule.id.clone(),
                                severity: rule.severity,
                                file: from_file.clone(),
                                line: 0,
                                column: 0,
                                message: format!(
                                    "{} imports {} which is not in the allowed list",
                                    pkg_rel, to_rel
                                ),
                                r#match: format!("import \"{}\"", to_pkg),
                                engine: "import_graph".to_string(),
                            })),
                        });
                    }
                }
            }
        }
    }

    let ran = if package_seen {
        Status::Valid
    } else {
        Status::Stale
    };
    (status(ran, String::new()), findings)
}

fn compile_glob(pattern: &String) -> Result<GlobSet, String> {
    build_globset(std::slice::from_ref(pattern))
        .ok_or_else(|| format!("bad path pattern: {pattern:?}"))
}

/// Extract imports from a single Go file using tree-sitter.
pub(crate) fn extract_imports_from_file(_path: &Path, source: &str) -> Vec<String> {
    let mut parser = Parser::new();
    parser
        .set_language(&tree_sitter_go::LANGUAGE.into())
        .expect("tree-sitter-go language load failed");

    let tree = match parser.parse(source, None) {
        Some(t) => t,
        None => return vec![],
    };

    let root = tree.root_node();
    let mut imports = Vec::new();
    collect_imports(root, source, &mut imports);
    imports
}

/// Recursively collect import path strings from the Go AST.
fn collect_imports(node: tree_sitter::Node, source: &str, imports: &mut Vec<String>) {
    if node.kind() == "import_spec" {
        if let Some(path_node) = node.child_by_field_name("path") {
            let raw = &source[path_node.byte_range()];
            let trimmed = raw.trim_matches('"').trim_matches('`').to_string();
            if !trimmed.is_empty() {
                imports.push(trimmed);
            }
        }
        return;
    }
    for i in 0..node.child_count() {
        if let Some(child) = node.child(i) {
            collect_imports(child, source, imports);
        }
    }
}

/// Extract the package path from a file (directory relative to project root).
pub(crate) fn file_to_package(file_path: &Path, project_root: &Path) -> String {
    if let Some(parent) = file_path.parent() {
        let rel = parent.strip_prefix(project_root).unwrap_or(parent);
        rel.to_string_lossy().replace('\\', "/")
    } else {
        String::new()
    }
}

/// Walk all Go files under the project, respecting target_files filter.
///
/// Test files are excluded. The Go implementation loads packages with `Tests`
/// disabled, so it never sees them; including them here made the engine report
/// dependency violations for imports that exist only in tests — a test crossing
/// a layer boundary to exercise it is not an architecture violation (INV-004).
pub(crate) fn collect_go_files(project: &Path, target_files: &[String]) -> Sources {
    let mut sources = Sources::new(project);
    let candidates = if !target_files.is_empty() {
        target_files
            .iter()
            // Both entry points must apply the same exclusions. `--staged` passes an
            // explicit list, and a fixture path in that list was analysed while
            // recursive discovery skipped it.
            .filter(|f| f.ends_with(".go") && !f.ends_with("_test.go") && !is_in_testdata(f))
            .map(|f| project.join(f))
            .collect()
    } else {
        let mut files = Vec::new();
        collect_go_files_recursive(project, &mut files);
        files
    };
    for file in candidates {
        if is_generated(&file) {
            sources.mark_analysed(&file);
        } else {
            sources.files.push(file);
        }
    }
    sources
}

/// True if the file carries Go's generated-code marker.
///
/// The convention (https://go.dev/s/generatedcode) is a line matching
/// `^// Code generated .* DO NOT EDIT\.$` appearing before the package clause,
/// and every Go analysis tool skips such files. verikt did not: across four real
/// repositories, 61% of all findings were in generated code — 76 of 126, almost
/// all in mockery-generated mocks — and not one of them could be acted on,
/// because regenerating restores them.
///
/// Telling users to configure `check.exclude` for a language-wide convention
/// puts the work on the wrong side (INV-005).
fn is_generated(path: &Path) -> bool {
    let Some(content) = read_text(path) else {
        return false;
    };
    for line in content.lines() {
        let trimmed = line.trim();
        // The marker must precede the package clause, so a later mention of the
        // phrase in prose or a string is not treated as a header.
        if trimmed.starts_with("package ") {
            return false;
        }
        if trimmed.starts_with("// Code generated ") && trimmed.ends_with(" DO NOT EDIT.") {
            return true;
        }
    }
    false
}

/// True if a project-relative path lies under a `testdata` directory.
fn is_in_testdata(rel: &str) -> bool {
    rel.split('/').any(|segment| segment == "testdata")
}

fn collect_go_files_recursive(dir: &Path, files: &mut Vec<PathBuf>) {
    for entry in walk::entries(dir) {
        let name = entry.name.as_str();
        if entry.is_dir {
            // testdata is excluded by the Go toolchain, so go/packages never
            // reports it and neither should the engine: fixtures deliberately
            // contain the anti-patterns and violations the detectors look for.
            // A fixture is still analysable by passing it as the project root.
            if name.starts_with('.') || matches!(name, "vendor" | "testdata") {
                continue;
            }
            // A directory with its own go.mod is a different module. Its packages
            // belong to that module's import path, so analysing them here reports
            // findings against a project the user did not ask about, under an
            // import path derived from the wrong module.
            if entry.path.join("go.mod").is_file() {
                continue;
            }
            collect_go_files_recursive(&entry.path, files);
        } else if name.ends_with(".go") && !name.ends_with("_test.go") {
            files.push(entry.path);
        }
    }
}

/// Build package→imports map for Go files.
fn build_pkg_imports_go(
    project: &Path,
    sources: &mut Sources,
) -> HashMap<String, Vec<(String, String)>> {
    let mut pkg_imports: HashMap<String, Vec<(String, String)>> = HashMap::new();
    for file_path in &sources.files.clone() {
        let Some(content) = read_text(file_path) else {
            continue; // not marked as analysed, so the client reports it
        };
        let from_pkg = file_to_package(file_path, project);
        let rel_file = walk::relative(project, file_path);

        // An entry even without imports: the package exists, so a rule about it ran.
        let imports = pkg_imports.entry(from_pkg).or_default();
        for to_pkg in extract_imports_from_file(file_path, &content) {
            imports.push((rel_file.clone(), to_pkg));
        }
        sources.mark_analysed(file_path);
    }
    pkg_imports
}

/// Build package→imports map for TypeScript files.
/// The map key is the **relative file path** (e.g. `src/domain/index.ts`) so that
/// component `In` globs like `src/domain/**` match correctly — using the parent
/// directory as key would produce `src/domain` which `src/domain/**` does not match
/// (globset `/**` requires at least one additional path component).
fn build_pkg_imports_ts(
    project: &Path,
    sources: &mut Sources,
) -> HashMap<String, Vec<(String, String)>> {
    let mut pkg_imports: HashMap<String, Vec<(String, String)>> = HashMap::new();
    for file_path in &sources.files.clone() {
        let Some(content) = read_text(file_path) else {
            continue; // not marked as analysed, so the client reports it
        };
        let rel_file = walk::relative(project, file_path);

        // An entry even without imports: the file exists, so a rule about it ran.
        let imports = pkg_imports.entry(rel_file.clone()).or_default();
        for to_pkg in typescript_imports::extract_ts_imports(file_path, &content, project) {
            imports.push((rel_file.clone(), to_pkg));
        }
        sources.mark_analysed(file_path);
    }
    pkg_imports
}

/// Strip the Go module root prefix from a package path, returning the relative path.
fn strip_module_prefix(pkg: &str, project_path: &str) -> String {
    let module_root = extract_module_root(project_path);
    if let Some(stripped) = pkg.strip_prefix(&module_root) {
        stripped.trim_start_matches('/').to_string()
    } else {
        pkg.to_string()
    }
}

/// Extract the Go module name from go.mod in the project root.
pub(crate) fn extract_module_root(project_path: &str) -> String {
    let go_mod = PathBuf::from(project_path).join("go.mod");
    if let Ok(content) = fs::read_to_string(&go_mod) {
        for line in content.lines() {
            if let Some(module) = line.strip_prefix("module ") {
                return module.trim().to_string();
            }
        }
    }
    PathBuf::from(project_path)
        .file_name()
        .map(|n| n.to_string_lossy().to_string())
        .unwrap_or_default()
}

// Keep petgraph in scope — used for future cycle detection.
#[allow(dead_code)]
fn build_digraph(imports: &[Import]) -> DiGraph<String, ()> {
    let mut graph = DiGraph::new();
    let mut indices: HashMap<String, NodeIndex> = HashMap::new();

    let get_or_insert = |g: &mut DiGraph<String, ()>,
                         indices: &mut HashMap<String, NodeIndex>,
                         pkg: &str|
     -> NodeIndex {
        if let Some(&idx) = indices.get(pkg) {
            idx
        } else {
            let idx = g.add_node(pkg.to_string());
            indices.insert(pkg.to_string(), idx);
            idx
        }
    };

    for imp in imports {
        let from = get_or_insert(&mut graph, &mut indices, &imp.from_pkg);
        let to = get_or_insert(&mut graph, &mut indices, &imp.to_pkg);
        graph.add_edge(from, to, ());
    }

    graph
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Generated code is not the author's to fix.
    ///
    /// Go's convention is a `// Code generated ... DO NOT EDIT.` line before the
    /// package clause, and every analysis tool skips such files. verikt did not:
    /// across four real repositories 61% of all findings were in generated code,
    /// almost all in mockery-generated mocks, and regenerating restores every one.
    #[test]
    fn collect_go_files_skips_generated_code() {
        let base = std::env::temp_dir().join("verikt-generated-skip");
        let project = base.join("project");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(project.join("internal")).unwrap();

        fs::write(project.join("internal").join("real.go"), "package p\n").unwrap();
        fs::write(
            project.join("internal").join("mock.go"),
            "// Code generated by mockery; DO NOT EDIT.\n\npackage p\n",
        )
        .unwrap();
        fs::write(
            project.join("internal").join("pb.go"),
            "// Code generated by protoc-gen-go. DO NOT EDIT.\n\npackage p\n",
        )
        .unwrap();
        // The marker must precede the package clause. A file that merely talks
        // about generated code is not generated.
        fs::write(
            project.join("internal").join("mentions.go"),
            "package p\n\n// Code generated by a tool should say DO NOT EDIT.\nfunc Explain() {}\n",
        )
        .unwrap();

        let mut names: Vec<String> = collect_go_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        names.sort();
        assert_eq!(
            names,
            vec!["mentions.go".to_string(), "real.go".to_string()],
            "got {names:?}"
        );

        // The --staged path applies the same exclusion.
        let explicit: Vec<String> = collect_go_files(
            &project,
            &[
                "internal/real.go".to_string(),
                "internal/mock.go".to_string(),
            ],
        )
        .files
        .iter()
        .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
        .collect();
        assert_eq!(explicit, vec!["real.go".to_string()], "got {explicit:?}");

        let _ = fs::remove_dir_all(&base);
    }

    /// A nested module is a different project and is not walked.
    ///
    /// Its packages belong to that module's import path, so analysing them here
    /// produces findings against code the user did not ask about — reported
    /// under an import path derived from the parent module, which does not exist.
    #[test]
    fn collect_go_files_stops_at_nested_modules() {
        let base = std::env::temp_dir().join("verikt-nested-module");
        let project = base.join("project");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(project.join("internal")).unwrap();
        fs::write(project.join("go.mod"), "module example.com/parent\n").unwrap();
        fs::write(project.join("internal").join("real.go"), "package p\n").unwrap();

        let nested = project.join("tools").join("gen");
        fs::create_dir_all(&nested).unwrap();
        fs::write(nested.join("go.mod"), "module example.com/unrelated\n").unwrap();
        fs::write(nested.join("main.go"), "package gen\n").unwrap();

        let names: Vec<String> = collect_go_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(names, vec!["real.go".to_string()], "got {names:?}");

        // Passing the nested module as the root still analyses it.
        let direct: Vec<String> = collect_go_files(&nested, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(direct, vec!["main.go".to_string()]);

        let _ = fs::remove_dir_all(&base);
    }

    /// INV-004: detectors never see test files. A test legitimately reaches
    /// across layers to assemble a fixture, so counting its imports reported
    /// violations for code that is not part of the architecture.
    ///
    /// The invariant had no engine test at all: dropping the `_test.go` filter
    /// from both branches of collect_go_files, and the guards in antipatterns.rs
    /// and metrics.rs, left `cargo test` fully green.
    #[test]
    fn collect_go_files_excludes_test_files() {
        let base = std::env::temp_dir().join("verikt-inv004-walk");
        let project = base.join("project");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(project.join("internal")).unwrap();
        fs::write(project.join("internal").join("real.go"), "package p\n").unwrap();
        fs::write(project.join("internal").join("real_test.go"), "package p\n").unwrap();

        let names: Vec<String> = collect_go_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(names, vec!["real.go".to_string()], "got {names:?}");

        // The explicit `--staged` list must apply the same exclusion.
        let explicit: Vec<String> = collect_go_files(
            &project,
            &[
                "internal/real.go".to_string(),
                "internal/real_test.go".to_string(),
            ],
        )
        .files
        .iter()
        .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
        .collect();
        assert_eq!(explicit, vec!["real.go".to_string()], "got {explicit:?}");

        let _ = fs::remove_dir_all(&base);
    }

    /// Both entry points into collect_go_files must apply the same exclusions.
    /// `--staged` supplies an explicit list, and a fixture path in that list was
    /// analysed while recursive discovery skipped it.
    #[test]
    fn collect_go_files_excludes_testdata_from_explicit_targets() {
        let project = std::env::temp_dir().join("verikt-target-testdata");
        let files = collect_go_files(
            &project,
            &[
                "internal/real.go".to_string(),
                "internal/testdata/fixture/bad.go".to_string(),
                "testdata/top.go".to_string(),
            ],
        )
        .files;
        let names: Vec<String> = files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(names, vec!["real.go".to_string()], "got {names:?}");
    }

    /// A symlink to a regular file is not project-local code either (INV-002). Only
    /// symlinked directories were skipped, so a linked file was still analysed.
    #[test]
    #[cfg(unix)]
    fn collect_go_files_skips_symlinked_files() {
        use std::os::unix::fs::symlink;

        let base = std::env::temp_dir().join("verikt-file-symlink");
        let project = base.join("project");
        let outside = base.join("outside");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(&project).unwrap();
        fs::create_dir_all(&outside).unwrap();
        fs::write(project.join("real.go"), "package p\n").unwrap();
        fs::write(outside.join("external.go"), "package q\n").unwrap();
        symlink(outside.join("external.go"), project.join("linked.go")).unwrap();

        let names: Vec<String> = collect_go_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(names, vec!["real.go".to_string()], "got {names:?}");

        let _ = fs::remove_dir_all(&base);
    }

    /// The Go toolchain ignores testdata, so go/packages never reports it and the
    /// Go implementation finds nothing there. The engine walked it, so fixtures
    /// that exist to trigger detectors were reported as real findings — `verikt
    /// check` on this repository failed on its own test fixtures.
    ///
    /// A fixture remains analysable by passing it as the project root, which is how
    /// the engine deps tests use theirs.
    #[test]
    fn collect_go_files_skips_testdata() {
        let base = std::env::temp_dir().join("verikt-testdata-skip");
        let project = base.join("project");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(project.join("internal")).unwrap();
        let fixture = project.join("internal").join("testdata").join("fixture");
        fs::create_dir_all(&fixture).unwrap();
        fs::write(
            project.join("internal").join("real.go"),
            "package internal\n",
        )
        .unwrap();
        fs::write(fixture.join("bad.go"), "package fixture\n").unwrap();

        let names: Vec<String> = collect_go_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert!(names.contains(&"real.go".to_string()), "got {names:?}");
        assert!(
            !names.contains(&"bad.go".to_string()),
            "testdata fixture was analysed: {names:?}"
        );

        // Passing the fixture itself as the project root still analyses it.
        let direct: Vec<String> = collect_go_files(&fixture, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert_eq!(direct, vec!["bad.go".to_string()]);

        let _ = fs::remove_dir_all(&base);
    }

    /// A symlinked directory is not project-local code (INV-002). `is_dir()`
    /// follows symlinks, so the walker used to descend into the link target —
    /// pulling in files from outside the project, and looping forever on a cycle.
    #[test]
    #[cfg(unix)]
    fn collect_go_files_skips_symlinked_dirs() {
        use std::os::unix::fs::symlink;

        let base = std::env::temp_dir().join("verikt-symlink-test");
        let project = base.join("project");
        let outside = base.join("outside");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(project.join("internal")).unwrap();
        fs::create_dir_all(&outside).unwrap();

        fs::write(
            project.join("internal").join("real.go"),
            "package internal\n",
        )
        .unwrap();
        fs::write(outside.join("external.go"), "package outside\n").unwrap();
        symlink(&outside, project.join("linked")).unwrap();

        let files = collect_go_files(&project, &[]).files;

        let names: Vec<String> = files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert!(names.contains(&"real.go".to_string()), "got {names:?}");
        assert!(
            !names.contains(&"external.go".to_string()),
            "symlinked directory was followed: {names:?}"
        );

        let _ = fs::remove_dir_all(&base);
    }

    #[test]
    fn extract_single_import() {
        let src = "package main\n\nimport \"fmt\"\n";
        let imports = extract_imports_from_file(Path::new("main.go"), src);
        assert_eq!(imports, vec!["fmt"]);
    }

    #[test]
    fn extract_grouped_imports() {
        let src = "package main\n\nimport (\n    \"fmt\"\n    \"os\"\n    \"github.com/diktahq/verikt/internal/scaffold\"\n)\n";
        let mut imports = extract_imports_from_file(Path::new("main.go"), src);
        imports.sort();
        assert_eq!(
            imports,
            vec!["fmt", "github.com/diktahq/verikt/internal/scaffold", "os",]
        );
    }

    #[test]
    fn extract_aliased_imports() {
        let src = "package main\n\nimport (\n    log \"github.com/rs/zerolog\"\n    _ \"github.com/lib/pq\"\n)\n";
        let mut imports = extract_imports_from_file(Path::new("main.go"), src);
        imports.sort();
        assert_eq!(imports, vec!["github.com/lib/pq", "github.com/rs/zerolog"]);
    }

    fn dependency_check(project: &Path, forbidden: &str) -> pb::CheckComplete {
        let request = CheckRequest {
            project_path: project.to_string_lossy().into_owned(),
            rules: vec![pb::Rule {
                id: "layers".into(),
                spec: Some(Spec::ImportGraph(pb::ImportGraphSpec {
                    package_pattern: "internal/**".into(),
                    forbidden: vec![forbidden.into()],
                    ..Default::default()
                })),
                ..Default::default()
            }],
            ..Default::default()
        };
        handle_import_graph_check(&request)
            .into_iter()
            .find_map(|r| match r.payload {
                Some(Payload::CheckComplete(c)) => Some(c),
                _ => None,
            })
            .expect("the check completes")
    }

    /// The client fails the check for a file that is not among these, so a file
    /// nobody could read must be missing, and one left out on purpose must not.
    #[test]
    fn the_files_analysed_are_named_and_an_unreadable_one_is_not() {
        let project = std::env::temp_dir().join("verikt-files-analysed");
        let _ = fs::remove_dir_all(&project);
        fs::create_dir_all(project.join("internal/target")).unwrap();
        fs::write(project.join("go.mod"), "module example.com/a\n").unwrap();
        fs::write(project.join("internal/target/a.go"), "package target\n").unwrap();
        fs::write(
            project.join("internal/gen.go"),
            "// Code generated by x. DO NOT EDIT.\npackage internal\n",
        )
        .unwrap();
        fs::write(project.join("internal/a_test.go"), "package internal\n").unwrap();
        let locked = project.join("internal/locked.go");
        fs::write(&locked, "package internal\n").unwrap();
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&locked, fs::Permissions::from_mode(0o000)).unwrap();

        let complete = dependency_check(&project, "cmd/**");

        assert_eq!(
            complete.files_analysed,
            vec!["internal/gen.go", "internal/target/a.go"]
        );
        fs::set_permissions(&locked, fs::Permissions::from_mode(0o644)).unwrap();
        let _ = fs::remove_dir_all(&project);
    }

    /// A pattern that does not compile was dropped, and the rule passed without it.
    #[test]
    fn a_rule_with_a_broken_pattern_is_invalid() {
        let project = std::env::temp_dir().join("verikt-broken-pattern");
        let _ = fs::remove_dir_all(&project);
        fs::create_dir_all(project.join("internal/a")).unwrap();
        fs::write(project.join("go.mod"), "module example.com/a\n").unwrap();
        fs::write(project.join("internal/a/a.go"), "package a\n").unwrap();

        let status = |forbidden| dependency_check(&project, forbidden).rule_statuses[0].status;

        assert_eq!(status("cmd/**"), i32::from(Status::Valid));
        assert_eq!(status("cmd/[/**"), i32::from(Status::Invalid));
        let _ = fs::remove_dir_all(&project);
    }
}
