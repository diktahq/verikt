use crate::globs::build_globset;
use crate::pb::{
    self, CheckComplete, CheckRequest, EngineResponse, Finding, RuleStatus,
    engine_response::Payload, rule::Spec, rule_status::Status,
};
use crate::sources::{Sources, read_code, relative};
use crate::syntax::visit;
use crate::typescript_imports::{Resolver, Target, ts_imports, ts_sources};
use globset::GlobSet;
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::time::Instant;
use tree_sitter::Parser;

/// One import that a file makes.
struct Import {
    file: String,
    /// As the rules name it: relative to the project when it is the project's own.
    target: String,
    /// As the file writes it.
    written: String,
    own: bool,
    unresolved: bool,
}

/// The imports of a project by where they are made: the Go package, or the TypeScript
/// file, so that `src/domain/**` matches a file right in `src/domain`.
type ImportMap = BTreeMap<String, Vec<Import>>;

/// Evaluates the import_graph rules over the files of the request, Go ones with
/// `scope.language` "go" or unset and TypeScript ones with "typescript".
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

    let (ts_rules, go_rules): (Vec<&pb::Rule>, Vec<&pb::Rule>) = req
        .rules
        .iter()
        .filter(|r| matches!(&r.spec, Some(Spec::ImportGraph(_))))
        .partition(|r| {
            r.scope
                .as_ref()
                .is_some_and(|s| s.language.eq_ignore_ascii_case("typescript"))
        });
    if ts_rules.is_empty() && go_rules.is_empty() {
        return vec![];
    }

    let mut complete = CheckComplete {
        rules_evaluated: (ts_rules.len() + go_rules.len()) as u32,
        ..Default::default()
    };
    let mut responses: Vec<EngineResponse> = Vec::new();
    for (rules, read) in [
        (go_rules, go_import_map as fn(&Path, &CheckRequest) -> _),
        (ts_rules, ts_import_map),
    ] {
        if rules.is_empty() {
            continue;
        }
        let (sources, imports): (Sources, ImportMap) = read(&project, req);
        complete.files_checked = complete.files_checked.max(sources.files.len() as u32);
        complete.files_analysed.extend(sources.analysed());
        for rule in rules {
            let (status, findings) = evaluate_rule(rule, &imports);
            complete.rule_statuses.push(status);
            for finding in findings {
                complete.findings_total += 1;
                match pb::Severity::try_from(finding.severity) {
                    Ok(pb::Severity::Error) => complete.findings_error += 1,
                    Ok(pb::Severity::Warning) => complete.findings_warning += 1,
                    _ => {}
                }
                responses.push(EngineResponse {
                    payload: Some(Payload::Finding(finding)),
                });
            }
        }
        complete.imports.extend(own_imports(imports));
    }
    complete.duration_ms = start.elapsed().as_secs_f64() * 1000.0;
    responses.push(EngineResponse {
        payload: Some(Payload::CheckComplete(complete)),
    });
    responses
}

/// The imports that the client compares with the files that were checked.
fn own_imports(imports: ImportMap) -> impl Iterator<Item = pb::Import> {
    imports
        .into_values()
        .flatten()
        .filter(|i| i.own || i.unresolved)
        .map(|i| pb::Import {
            file: i.file,
            target: i.target,
            unresolved: i.unresolved,
        })
}

/// Evaluates one rule. Returns how it ran, and its findings. A pattern that does not
/// compile makes the rule invalid: leaving it out would allow what it forbids.
fn evaluate_rule(rule: &pb::Rule, imports: &ImportMap) -> (RuleStatus, Vec<Finding>) {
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
    let (packages, forbidden, allowed) = match compiled {
        Ok(globs) => globs,
        Err(e) => return (status(Status::Invalid, e), vec![]),
    };

    // Stale means that the pattern matches no package, not that it found nothing.
    let mut package_seen = false;
    let mut findings = Vec::new();
    for (package, made) in imports {
        if !packages.is_match(package) {
            continue;
        }
        package_seen = true;
        for import in made {
            // allowed_only lists alternatives: matching any one of them permits the import.
            if allowed.iter().any(|g| g.is_match(&import.target)) {
                continue;
            }
            let message = if forbidden.iter().any(|g| g.is_match(&import.target)) {
                format!("{package} must not import {}", import.target)
            } else if !allowed.is_empty() && import.own {
                format!(
                    "{package} imports {} which is not in the allowed list",
                    import.target
                )
            } else {
                continue;
            };
            findings.push(Finding {
                rule_id: rule.id.clone(),
                severity: rule.severity,
                file: import.file.clone(),
                message,
                r#match: format!("import {:?}", import.written),
                engine: "import_graph".to_string(),
                ..Default::default()
            });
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

/// The import paths in Go source.
pub(crate) fn go_imports(source: &str) -> Vec<String> {
    let mut parser = Parser::new();
    parser
        .set_language(&tree_sitter_go::LANGUAGE.into())
        .expect("tree-sitter-go language load failed");
    let Some(tree) = parser.parse(source, None) else {
        return vec![];
    };

    let mut imports = Vec::new();
    visit(tree.root_node(), |node| {
        if node.kind() != "import_spec" {
            return true;
        }
        if let Some(path) = node.child_by_field_name("path") {
            let path = source[path.byte_range()].trim_matches(['"', '`']);
            if !path.is_empty() {
                imports.push(path.to_string());
            }
        }
        false
    });
    imports
}

/// The package of a Go file: its folder, relative to the project.
pub(crate) fn file_to_package(file_path: &Path, project_root: &Path) -> String {
    file_path
        .parent()
        .map(|dir| relative(project_root, dir))
        .unwrap_or_default()
}

/// The Go files among `target_files`, without the generated ones.
pub(crate) fn go_sources(project: &Path, target_files: &[String]) -> Sources {
    let mut sources = Sources::new(project, target_files, |f| f.ends_with(".go"));
    let (generated, own) = std::mem::take(&mut sources.files)
        .into_iter()
        .partition(|file| read_code(file).is_some_and(|source| is_generated(&source)));
    let generated: Vec<PathBuf> = generated;
    sources.files = own;
    for file in generated {
        sources.mark_analysed(&file); // left out on purpose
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
fn is_generated(source: &str) -> bool {
    let mut in_comment = false;
    for line in source.lines() {
        // Inside /* */ the marker is text about it, as it is after the package clause.
        if in_comment {
            in_comment = !line.contains("*/");
            continue;
        }
        if line.starts_with("package ") {
            return false;
        }
        if line.starts_with("// Code generated ") && line.ends_with(" DO NOT EDIT.") {
            return true;
        }
        in_comment = line
            .rfind("/*")
            .is_some_and(|start| !line.starts_with("//") && !line[start..].contains("*/"));
    }
    false
}

/// The package that a Go import path names, relative to the module, or None when it is
/// not in the module.
pub(crate) fn in_module<'p>(import_path: &'p str, module: &str) -> Option<&'p str> {
    if module.is_empty() {
        return None;
    }
    let rest = import_path.strip_prefix(module)?;
    if rest.is_empty() {
        return Some(rest);
    }
    rest.strip_prefix('/')
}

fn go_import_map(project: &Path, req: &CheckRequest) -> (Sources, ImportMap) {
    let mut sources = go_sources(project, &req.target_files);
    let mut imports = ImportMap::new();
    for file in &sources.files.clone() {
        let Some(source) = read_code(file) else {
            continue; // not marked as analysed, so the client reports it
        };
        // An entry even without imports: the package exists, so a rule about it ran.
        let made = imports.entry(file_to_package(file, project)).or_default();
        for written in go_imports(&source) {
            let package = in_module(&written, &req.module_path).map(String::from);
            made.push(Import {
                file: relative(project, file),
                own: package.is_some(),
                target: package.unwrap_or_else(|| written.clone()),
                written,
                unresolved: false,
            });
        }
        sources.mark_analysed(file);
    }
    (sources, imports)
}

fn ts_import_map(project: &Path, req: &CheckRequest) -> (Sources, ImportMap) {
    let mut sources = ts_sources(project, &req.target_files);
    let resolver = Resolver::new(project, &req.target_files, &req.aliases);
    let mut imports = ImportMap::new();
    for file in &sources.files.clone() {
        let Some(source) = read_code(file) else {
            continue; // not marked as analysed, so the client reports it
        };
        let made = imports.entry(relative(project, file)).or_default();
        for written in ts_imports(file, &source) {
            let (target, own, unresolved) = match resolver.resolve(file, &written) {
                Target::Own(target) => (target, true, false),
                Target::Package(name) => (name, false, false),
                Target::Unresolved(name) => (name, false, true),
            };
            made.push(Import {
                file: relative(project, file),
                target,
                written,
                own,
                unresolved,
            });
        }
        sources.mark_analysed(file);
    }
    (sources, imports)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;

    /// Go's marker for generated code, and what only looks like it.
    #[test]
    fn generated_code_is_known_by_its_marker() {
        for source in [
            "// Code generated by mockery; DO NOT EDIT.\n\npackage p\n",
            "// Copyright\n\n// Code generated by protoc-gen-go. DO NOT EDIT.\npackage p\n",
            "/* Copyright */\n// Code generated by x. DO NOT EDIT.\npackage p\n",
        ] {
            assert!(is_generated(source), "{source}");
        }
        for source in [
            "package p\n\n// Code generated by x. DO NOT EDIT.\n",
            "/*\n// Code generated by x. DO NOT EDIT.\n*/\npackage p\n",
            "// This is not:\n//   // Code generated by x. DO NOT EDIT.\npackage p\n",
        ] {
            assert!(!is_generated(source), "{source}");
        }
    }

    #[test]
    fn a_module_does_not_hold_the_one_whose_name_goes_on() {
        assert_eq!(in_module("a.b/app/db", "a.b/app"), Some("db"));
        assert_eq!(in_module("a.b/app", "a.b/app"), Some(""));
        assert_eq!(in_module("a.b/app2/db", "a.b/app"), None);
        assert_eq!(in_module("fmt", ""), None);
    }

    #[test]
    fn extract_single_import() {
        let src = "package main\n\nimport \"fmt\"\n";
        let imports = go_imports(src);
        assert_eq!(imports, vec!["fmt"]);
    }

    #[test]
    fn extract_grouped_imports() {
        let src = "package main\n\nimport (\n    \"fmt\"\n    \"os\"\n    \"github.com/diktahq/verikt/internal/scaffold\"\n)\n";
        let mut imports = go_imports(src);
        imports.sort();
        assert_eq!(
            imports,
            vec!["fmt", "github.com/diktahq/verikt/internal/scaffold", "os",]
        );
    }

    #[test]
    fn extract_aliased_imports() {
        let src = "package main\n\nimport (\n    log \"github.com/rs/zerolog\"\n    _ \"github.com/lib/pq\"\n)\n";
        let mut imports = go_imports(src);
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
            target_files: crate::test_files::listing(project),
            module_path: "example.com/a".into(),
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
