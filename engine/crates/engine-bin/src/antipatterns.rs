use crate::import_graph::{collect_go_files, file_to_package};
use crate::pb::{
    self, CheckComplete, CheckRequest, EngineResponse, Finding, RuleStatus,
    engine_response::Payload, rule::Spec, rule_status::Status,
};
use crate::walk::read_text;
use std::collections::HashMap;
use std::path::PathBuf;
use std::time::Instant;
use tree_sitter::{Node, Parser};

/// A pre-rule-assignment finding from a specific detector.
#[derive(Debug)]
struct DetFinding {
    detector: &'static str,
    file: String,
    line: u32,
    message: String,
}

pub fn handle_anti_pattern_check(req: &CheckRequest) -> Vec<EngineResponse> {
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

    let ap_rules: Vec<_> = req
        .rules
        .iter()
        .filter(|r| matches!(&r.spec, Some(Spec::AntiPattern(_))))
        .collect();

    if ap_rules.is_empty() {
        return vec![];
    }

    let mut sources = collect_go_files(&project, &req.target_files);

    let mut all_findings: Vec<DetFinding> = Vec::new();
    // god_packages: aggregate exported symbol counts per directory (dir_rel → count)
    let mut pkg_exports: HashMap<String, u32> = HashMap::new();
    // Cross-package state for the layering detectors, which cannot be decided
    // from a single file: package → its direct imports, and every package seen.
    let mut pkg_imports: HashMap<String, Vec<String>> = HashMap::new();
    // global_mutable_state is decided after every file has been read. A `var`
    // holding a composite literal is only mutable state if something writes to
    // it, and the write is routinely in another file — a sibling in the same
    // package, or an importing package assigning through a selector. Deciding
    // per file made the exported case undecidable, so it was reported
    // unconditionally: across six real repositories that produced five findings
    // and five were static lookup tables (INV-005).
    let mut global_candidates: Vec<GlobalCandidate> = Vec::new();
    let mut mutations = MutationIndex::default();

    for file_path in &sources.files.clone() {
        let Some(content) = read_text(file_path) else {
            continue; // not marked as analysed, so the client reports it
        };
        let rel_file = file_path
            .strip_prefix(&project)
            .unwrap_or(file_path)
            .to_string_lossy()
            .replace('\\', "/");

        // Anti-patterns in tests are acceptable — skip.
        if rel_file.ends_with("_test.go") {
            continue;
        }

        let pkg_path = file_to_package(file_path, &project);
        let source = content.as_bytes();

        let mut parser = Parser::new();
        parser
            .set_language(&tree_sitter_go::LANGUAGE.into())
            .expect("tree-sitter-go language load failed");
        let tree = match parser.parse(source, None) {
            Some(t) => t,
            None => continue,
        };
        let root = tree.root_node();

        global_candidates.extend(collect_global_mutable_candidates(
            root, source, &rel_file, &pkg_path,
        ));
        collect_mutation_targets(root, source, &pkg_path, &mut mutations);
        all_findings.extend(detect_init_abuse(root, source, &rel_file));
        all_findings.extend(detect_naked_goroutines(root, source, &rel_file));
        all_findings.extend(detect_swallowed_errors(root, source, &rel_file));
        all_findings.extend(detect_context_background(root, source, &rel_file));
        all_findings.extend(detect_sql_concatenation(root, source, &rel_file));
        all_findings.extend(detect_uuid_v4_as_key(root, source, &rel_file));
        all_findings.extend(detect_fat_handlers(root, source, &rel_file, &pkg_path));
        all_findings.extend(detect_nil_map_write(root, source, &rel_file));
        all_findings.extend(detect_type_assertion_without_ok(root, source, &rel_file));

        // Exported symbol count for god_package detection.
        let dir_rel = file_path
            .parent()
            .and_then(|d| d.strip_prefix(&project).ok())
            .map(|d| d.to_string_lossy().replace('\\', "/"))
            .unwrap_or_default();
        let count = count_exported_symbols(root, source);
        *pkg_exports.entry(dir_rel).or_default() += count;

        pkg_imports.entry(pkg_path.clone()).or_default().extend(
            crate::import_graph::extract_imports_from_file(file_path, &content),
        );
        sources.mark_analysed(file_path);
    }

    // Cross-package layering detectors (post-pass: they need every package).
    let module_root = crate::import_graph::extract_module_root(&project.to_string_lossy());
    all_findings.extend(detect_domain_imports_adapter(&pkg_imports, &module_root));
    let mut packages: Vec<String> = pkg_imports.keys().cloned().collect();
    packages.sort();
    all_findings.extend(detect_mvc_in_hexagonal(&packages));

    // global_mutable_state (post-pass: needs every write in the project).
    //
    // Go has no const map or const slice, so `var x = map[K]V{...}` is the only
    // way to express a lookup table. Reporting one names a construct the
    // language requires, and prescribing dependency injection for static data
    // makes the code worse. Evidence of a write is what separates state from a
    // table, so that is what this waits for.
    for candidate in &global_candidates {
        if !candidate.mutated_in_own_file && !mutations.mutates(&candidate.pkg, &candidate.name) {
            continue;
        }
        all_findings.push(DetFinding {
            detector: "global_mutable_state",
            file: candidate.file.clone(),
            line: candidate.line,
            message: format!(
                "global mutable variable {:?} — use dependency injection instead",
                candidate.name
            ),
        });
    }

    // god_package findings (cross-file, per directory).
    for (dir, count) in &pkg_exports {
        if *count > 40 {
            all_findings.push(DetFinding {
                detector: "god_package",
                file: if dir.is_empty() {
                    ".".to_string()
                } else {
                    format!("{}/", dir)
                },
                line: 0,
                message: format!(
                    "package has {} exported symbols — consider splitting by responsibility",
                    count
                ),
            });
        }
    }

    // Match findings to rules, emit EngineResponse messages.
    let mut responses: Vec<EngineResponse> = Vec::new();
    let mut findings_total = 0u32;
    let mut findings_error = 0u32;
    let mut findings_warning = 0u32;
    let mut findings_info = 0u32;
    let mut rule_statuses: Vec<RuleStatus> = Vec::new();

    for rule in &ap_rules {
        let spec = match &rule.spec {
            Some(Spec::AntiPattern(s)) => s,
            _ => continue,
        };

        for f in &all_findings {
            // Empty detectors list = all detectors enabled.
            if !spec.detectors.is_empty() && !spec.detectors.iter().any(|d| d == f.detector) {
                continue;
            }

            findings_total += 1;
            match rule.severity {
                s if s == pb::Severity::Error as i32 => findings_error += 1,
                s if s == pb::Severity::Warning as i32 => findings_warning += 1,
                s if s == pb::Severity::Info as i32 => findings_info += 1,
                _ => {}
            }

            responses.push(EngineResponse {
                payload: Some(Payload::Finding(Finding {
                    rule_id: rule.id.clone(),
                    severity: rule.severity,
                    file: f.file.clone(),
                    line: f.line,
                    column: 0,
                    message: f.message.clone(),
                    r#match: f.detector.to_string(),
                    engine: "anti_pattern".to_string(),
                })),
            });
        }

        // Stale means the rule could not run — there was nothing in scope to
        // analyse. It does not mean the detectors found nothing: a clean project
        // is the success case, and reporting it as a broken rule is how the grep
        // engine came to fail every compliant repository.
        rule_statuses.push(RuleStatus {
            rule_id: rule.id.clone(),
            status: if sources.files.is_empty() {
                Status::Stale
            } else {
                Status::Valid
            }
            .into(),
            error: String::new(),
        });
    }

    let duration_ms = start.elapsed().as_secs_f64() * 1000.0;

    responses.push(EngineResponse {
        payload: Some(Payload::CheckComplete(CheckComplete {
            files_checked: sources.files.len() as u32,
            rules_evaluated: ap_rules.len() as u32,
            findings_total,
            findings_error,
            findings_warning,
            findings_info,
            duration_ms,
            rule_statuses,
            files_analysed: sources.analysed(),
        })),
    });

    responses
}

// ─── Detectors ───────────────────────────────────────────────────────────────

/// Detect package-level mutable variables (maps, slices, channels, pointers,
/// composite literals, make() calls). Skips error sentinels and blank identifiers.
/// A package-level `var` that holds mutable state, pending evidence that
/// anything actually writes to it.
struct GlobalCandidate {
    name: String,
    file: String,
    line: u32,
    pkg: String,
    mutated_in_own_file: bool,
}

/// Every write the project performs, indexed two ways.
///
/// `qualified` holds (package, name) for writes through a bare identifier, which
/// is how a package mutates its own variable. `by_field` holds just the name for
/// writes through a selector — `cfg.Registry[k] = v` from an importing package —
/// because the alias in front of the dot says nothing about which package it
/// resolves to without full type resolution.
#[derive(Default)]
struct MutationIndex {
    qualified: std::collections::HashSet<(String, String)>,
    by_field: std::collections::HashSet<String>,
}

impl MutationIndex {
    fn mutates(&self, pkg: &str, name: &str) -> bool {
        self.qualified
            .contains(&(pkg.to_string(), name.to_string()))
            || self.by_field.contains(name)
    }
}

fn collect_global_mutable_candidates<'a>(
    root: Node<'a>,
    source: &[u8],
    file: &str,
    pkg: &str,
) -> Vec<GlobalCandidate> {
    let mut candidates = Vec::new();

    for i in 0..root.named_child_count() {
        let node = match root.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        if node.kind() != "var_declaration" {
            continue;
        }

        for j in 0..node.named_child_count() {
            let spec = match node.named_child(j) {
                Some(n) => n,
                None => continue,
            };
            if spec.kind() != "var_spec" {
                continue;
            }

            let mut names: Vec<(String, u32)> = Vec::new();
            let mut is_mutable = false;

            for k in 0..spec.named_child_count() {
                let child = match spec.named_child(k) {
                    Some(n) => n,
                    None => continue,
                };
                match child.kind() {
                    "identifier" => {
                        let name = node_text(child, source).to_string();
                        let line = line_of(child);
                        names.push((name, line));
                    }
                    k if is_mutable_type_kind(k) => {
                        is_mutable = true;
                    }
                    "expression_list" => {
                        if contains_mutable_value(child, source) {
                            is_mutable = true;
                        }
                    }
                    "composite_literal" | "call_expression"
                        if contains_mutable_value(child, source) =>
                    {
                        is_mutable = true;
                    }
                    _ => {}
                }
            }

            if is_mutable {
                for (name, line) in names {
                    if name == "_" || name.starts_with("Err") || name.starts_with("err") {
                        continue;
                    }
                    candidates.push(GlobalCandidate {
                        mutated_in_own_file: is_mutated_in_file(root, source, &name),
                        name,
                        file: file.to_string(),
                        line,
                        pkg: pkg.to_string(),
                    });
                }
            }
        }
    }

    candidates
}

/// Record every package-level write in this file into the project-wide index.
fn collect_mutation_targets(root: Node, source: &[u8], pkg: &str, index: &mut MutationIndex) {
    let mut record = |target: Node, source: &[u8]| match target.kind() {
        // registry = ...
        "identifier" => {
            index
                .qualified
                .insert((pkg.to_string(), node_text(target, source).to_string()));
        }
        // registry[k] = ...  /  cfg.Registry[k] = ...
        "index_expression" => {
            if let Some(operand) = target.child_by_field_name("operand") {
                match operand.kind() {
                    "identifier" => {
                        index
                            .qualified
                            .insert((pkg.to_string(), node_text(operand, source).to_string()));
                    }
                    "selector_expression" => {
                        if let Some(field) = operand.child_by_field_name("field") {
                            index.by_field.insert(node_text(field, source).to_string());
                        }
                    }
                    _ => {}
                }
            }
        }
        // cfg.Registry = ...
        "selector_expression" => {
            if let Some(field) = target.child_by_field_name("field") {
                index.by_field.insert(node_text(field, source).to_string());
            }
        }
        _ => {}
    };

    let mut assignments: Vec<Node> = Vec::new();
    collect_nodes(root, "assignment_statement", &mut assignments);
    for node in &assignments {
        let Some(left) = node.child_by_field_name("left") else {
            continue;
        };
        for i in 0..left.named_child_count() {
            if let Some(target) = left.named_child(i) {
                record(target, source);
            }
        }
    }

    // delete(registry, k) — and delete(cfg.Registry, k).
    let mut calls: Vec<Node> = Vec::new();
    collect_nodes(root, "call_expression", &mut calls);
    for call in &calls {
        let is_delete = call
            .child_by_field_name("function")
            .map(|f| node_text(f, source) == "delete")
            .unwrap_or(false);
        if !is_delete {
            continue;
        }
        if let Some(args) = call.child_by_field_name("arguments")
            && let Some(first) = args.named_child(0)
        {
            record(first, source);
        }
    }
}

/// True if the file writes to `name` anywhere after its declaration.
///
/// Recognises the four ways a package-level table is mutated in practice:
/// reassignment, index assignment, `delete`, and `append` assigned back. All
/// four are syntactic, so this stays a cheap tree walk.
///
/// It sees one file. A table mutated from a sibling file in the same package is
/// therefore missed — a deliberate false negative, because the alternative is
/// reporting every lookup table in every package, and a detector that is wrong
/// most of the time is worth less than one that occasionally misses. Exported
/// names are exempt from this reasoning and always reported.
fn is_mutated_in_file(root: Node, source: &[u8], name: &str) -> bool {
    let mut assignments: Vec<Node> = Vec::new();
    collect_nodes(root, "assignment_statement", &mut assignments);
    for node in &assignments {
        let Some(left) = node.child_by_field_name("left") else {
            continue;
        };
        for i in 0..left.named_child_count() {
            let Some(target) = left.named_child(i) else {
                continue;
            };
            let written = match target.kind() {
                // cache = ...
                "identifier" => node_text(target, source) == name,
                // cache[k] = ...
                "index_expression" => target
                    .child_by_field_name("operand")
                    .is_some_and(|o| node_text(o, source) == name),
                _ => false,
            };
            if written {
                return true;
            }
        }
    }

    // delete(cache, k) — and any other builtin that mutates its first argument.
    let mut calls: Vec<Node> = Vec::new();
    collect_nodes(root, "call_expression", &mut calls);
    for call in &calls {
        let function = call
            .child_by_field_name("function")
            .map(|f| node_text(f, source))
            .unwrap_or("");
        if function != "delete" {
            continue;
        }
        if let Some(args) = call.child_by_field_name("arguments")
            && let Some(first) = args.named_child(0)
            && node_text(first, source) == name
        {
            return true;
        }
    }

    false
}

/// Detect init() functions with > 5 statements or heavy side effects (I/O, network).
fn detect_init_abuse<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    let mut findings = Vec::new();

    for i in 0..root.named_child_count() {
        let node = match root.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        if node.kind() != "function_declaration" {
            continue;
        }
        let name_node = match node.child_by_field_name("name") {
            Some(n) => n,
            None => continue,
        };
        if node_text(name_node, source) != "init" {
            continue;
        }
        let body = match node.child_by_field_name("body") {
            Some(b) => b,
            None => continue,
        };

        let stmt_count = count_all_statements(body);
        if stmt_count > 5 {
            findings.push(DetFinding {
                detector: "init_abuse",
                file: file.to_string(),
                line: line_of(node),
                message: format!(
                    "init() has {} statements — move complex logic to explicit setup functions",
                    stmt_count
                ),
            });
            continue; // don't also emit init_side_effects for the same init
        }

        if has_heavy_side_effects(body, source) {
            findings.push(DetFinding {
                detector: "init_side_effects",
                file: file.to_string(),
                line: line_of(node),
                message:
                    "init() performs I/O or network calls — use explicit initialization for testability"
                        .to_string(),
            });
        }
    }

    findings
}

/// True if the package is part of the domain (inner) layer.
///
/// Package paths are project-relative directories ("internal/domain"), so a
/// leading separator is added before testing: without it a top-level `domain/`
/// package would not match "/domain".
fn is_domain_package(pkg_path: &str) -> bool {
    let normalized = format!("/{pkg_path}");
    normalized.contains("/domain") || normalized.contains("/core") || normalized.contains("/port")
}

/// True if the import refers to an adapter (outer) layer package of *this*
/// project.
///
/// The module root is stripped before the markers are tested. Matching the raw
/// import path meant the module name was searched too, so every first-party
/// import in `github.com/acme/infra-tools` matched "/infra"; and a third-party
/// dependency called `handler-kit` counted as this project's handler layer.
/// Only packages below the module root can violate the project's own dependency
/// direction.
fn is_adapter_package(import_path: &str, module_root: &str) -> bool {
    let relative = match import_path.strip_prefix(module_root) {
        Some(rest) => rest,
        None => return false, // third-party or stdlib: not our adapter layer
    };
    let normalized = format!("/{}", relative.trim_start_matches('/'));
    [
        "/adapter",
        "/infrastructure",
        "/infra",
        "/handler",
        "/repository",
        "/controller",
    ]
    .iter()
    .any(|marker| normalized.contains(marker))
}

/// Domain packages that import adapter packages — the dependency rule inverted.
///
/// Cross-package, so it runs as a post-pass over every file's imports rather than
/// per file. The engine path skipped this check entirely until it was ported
/// here, which is why it is cross-package rather than per-file.
fn detect_domain_imports_adapter(
    pkg_imports: &HashMap<String, Vec<String>>,
    module_root: &str,
) -> Vec<DetFinding> {
    let mut pkgs: Vec<&String> = pkg_imports.keys().collect();
    pkgs.sort();

    let mut findings = Vec::new();
    for pkg in pkgs {
        if !is_domain_package(pkg) {
            continue;
        }
        let mut imports = pkg_imports[pkg].clone();
        imports.sort();
        imports.dedup();
        for import in imports {
            if is_adapter_package(&import, module_root) {
                findings.push(DetFinding {
                    detector: "domain_imports_adapter",
                    file: pkg.clone(),
                    line: 0,
                    message: format!(
                        "domain package imports adapter {import:?} — dependencies must point inward"
                    ),
                });
            }
        }
    }
    findings
}

/// MVC-shaped packages (models/, controllers/, views/) inside a project that also
/// shows hexagonal markers. Mirrors `checker.detectMVCInHexagonal`.
fn detect_mvc_in_hexagonal(packages: &[String]) -> Vec<DetFinding> {
    let has_hexagonal = packages.iter().any(|p| {
        let normalized = format!("/{p}");
        normalized.contains("/domain") || normalized.contains("/port")
    });
    if !has_hexagonal {
        return Vec::new();
    }

    let mut mvc: Vec<&String> = packages
        .iter()
        .filter(|p| {
            let last = p.rsplit('/').next().unwrap_or(p);
            matches!(last, "models" | "controllers" | "views")
        })
        .collect();
    mvc.sort();

    mvc.into_iter()
        .map(|pkg| DetFinding {
            detector: "mvc_in_hexagonal",
            file: pkg.clone(),
            line: 0,
            message: format!(
                "MVC package {pkg:?} in hexagonal project — use domain/port/adapter layers instead"
            ),
        })
        .collect()
}

/// Writes to a map that was declared but never allocated.
///
/// `var m map[K]V` allocates nothing and writing to a nil map panics at runtime,
/// unlike reading one which returns the zero value.
///
/// Analysis is per function, because that is the scope a local declaration lives
/// in. Tracking allocations across the whole file meant one `m := make(map…)`
/// anywhere suppressed every `var m map[K]V` bug elsewhere in it — and `m`,
/// `result` and `cache` are exactly the names that repeat, so the detector was
/// close to inert outside single-function examples.
///
/// Package-scope declarations are the exception: they are visible everywhere, so
/// an allocation anywhere in the file (an `init()`, typically) does make the
/// write safe.
fn detect_nil_map_write<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    let package_declared = unallocated_map_declarations(root, source, true);
    let file_assigned = assigned_identifiers(root, source);

    let mut scopes: Vec<Node> = Vec::new();
    collect_nodes(root, "function_declaration", &mut scopes);
    collect_nodes(root, "method_declaration", &mut scopes);

    let mut findings = Vec::new();
    for scope in &scopes {
        let mut declared = unallocated_map_declarations(*scope, source, false);
        let mut assigned = assigned_identifiers(*scope, source);

        // A package-level map is in scope here too, and any allocation of it in
        // the file counts.
        for name in &package_declared {
            declared.push(name.clone());
            if file_assigned.contains(name) {
                assigned.push(name.clone());
            }
        }

        findings.extend(nil_map_writes_in(
            *scope, source, file, &declared, &assigned,
        ));
    }
    findings
}

/// Names of maps declared with `var x map[K]V` and no value.
///
/// `package_scope` selects declarations directly under the file rather than
/// inside a function body. Every name of a grouped declaration is collected:
/// `child_by_field_name` returns only the first, so `var a, b map[string]int`
/// left `b` untracked.
fn unallocated_map_declarations(scope: Node, source: &[u8], package_scope: bool) -> Vec<String> {
    let mut specs: Vec<Node> = Vec::new();
    collect_nodes(scope, "var_spec", &mut specs);

    let mut names = Vec::new();
    for spec in specs {
        if package_scope != is_package_scope(spec) {
            continue;
        }
        let has_value = spec.child_by_field_name("value").is_some();
        let is_map = spec
            .child_by_field_name("type")
            .map(|t| t.kind() == "map_type")
            .unwrap_or(false);
        if !is_map || has_value {
            continue;
        }
        let mut cursor = spec.walk();
        for name in spec.children_by_field_name("name", &mut cursor) {
            names.push(node_text(name, source).to_string());
        }
    }
    names
}

/// True if the declaration sits at file scope rather than inside a function.
fn is_package_scope(spec: Node) -> bool {
    let mut node = spec;
    while let Some(parent) = node.parent() {
        match parent.kind() {
            "function_declaration" | "method_declaration" | "func_literal" => return false,
            _ => node = parent,
        }
    }
    true
}

/// Identifiers that may have been given a value: assigned, short-declared, or
/// had their address taken.
///
/// The address case is what stops a false positive at error severity. In
///
///     var cfg map[string]any
///     json.Unmarshal(data, &cfg)
///     cfg["k"] = v
///
/// Unmarshal allocates the map, and the write is safe. Passing `&cfg` hands the
/// variable to something this analysis cannot see, so it cannot claim the map is
/// unallocated — the same reasoning that keeps exported variables reported: the
/// absence of evidence is only evidence when nothing else can reach it (INV-005).
///
/// The cost is a genuine nil-map write missed when the address is taken for some
/// unrelated reason. Against a finding that fails a build and whose remedy is a
/// redundant make(), that is the better trade.
fn assigned_identifiers(scope: Node, source: &[u8]) -> Vec<String> {
    let mut assignments: Vec<Node> = Vec::new();
    collect_nodes(scope, "assignment_statement", &mut assignments);
    let mut short_decls: Vec<Node> = Vec::new();
    collect_nodes(scope, "short_var_declaration", &mut short_decls);

    let mut names = Vec::new();
    for node in assignments.iter().chain(short_decls.iter()) {
        if let Some(left) = node.child_by_field_name("left") {
            for i in 0..left.named_child_count() {
                if let Some(target) = left.named_child(i)
                    && target.kind() == "identifier"
                {
                    names.push(node_text(target, source).to_string());
                }
            }
        }
    }

    // `&cfg` — the address escapes, so something unseen may allocate it.
    let mut unary: Vec<Node> = Vec::new();
    collect_nodes(scope, "unary_expression", &mut unary);
    for node in &unary {
        let is_address = node
            .child_by_field_name("operator")
            .map(|op| node_text(op, source) == "&")
            .unwrap_or(false);
        if !is_address {
            continue;
        }
        if let Some(operand) = node.child_by_field_name("operand")
            && operand.kind() == "identifier"
        {
            names.push(node_text(operand, source).to_string());
        }
    }

    names
}

fn nil_map_writes_in(
    scope: Node,
    source: &[u8],
    file: &str,
    declared: &[String],
    assigned: &[String],
) -> Vec<DetFinding> {
    let mut assignments: Vec<Node> = Vec::new();
    collect_nodes(scope, "assignment_statement", &mut assignments);

    let mut findings = Vec::new();
    for node in &assignments {
        let left = match node.child_by_field_name("left") {
            Some(l) => l,
            None => continue,
        };
        for i in 0..left.named_child_count() {
            let target = match left.named_child(i) {
                Some(t) if t.kind() == "index_expression" => t,
                _ => continue,
            };
            let operand = match target.child_by_field_name("operand") {
                Some(o) => o,
                None => continue,
            };
            let name = node_text(operand, source).to_string();
            if !declared.contains(&name) || assigned.contains(&name) {
                continue;
            }
            findings.push(DetFinding {
                detector: "nil_map_write",
                file: file.to_string(),
                line: line_of(target),
                message: format!(
                    "write to map {name} which is declared but never allocated — writing to a nil map panics; allocate it with make() first"
                ),
            });
        }
    }
    findings
}

/// Single-value type assertions, which panic when the value holds another type.
///
/// The two-value form and a type switch both make the failure explicit. Warning
/// severity: asserting without the comma-ok form is legitimate when the type is
/// genuinely known.
fn detect_type_assertion_without_ok<'a>(
    root: Node<'a>,
    source: &[u8],
    file: &str,
) -> Vec<DetFinding> {
    let mut assertions: Vec<Node> = Vec::new();
    collect_nodes(root, "type_assertion_expression", &mut assertions);

    let mut findings = Vec::new();
    for assertion in assertions {
        if assertion_has_ok_binding(assertion) {
            continue;
        }
        // The programmer has already discriminated, in a form Go's type system
        // does not carry to this expression. 51 findings across expert libraries
        // were of this shape:
        //
        //     switch f.Type {
        //     case ErrorType:
        //         encodeError(f.Key, f.Interface.(error), enc)   // proven by the case
        //     }
        //
        //     func (p *Pool[T]) Get() T { return p.pool.Get().(T) }  // only holds T
        //
        // The detector's own contract says a bare assertion is legitimate when
        // the type is known; reporting these anyway states something the author
        // has already established (INV-005).
        if assertion_is_discriminated(assertion)
            || assertion_targets_type_parameter(assertion, source)
        {
            continue;
        }
        findings.push(DetFinding {
            detector: "type_assertion_without_ok",
            file: file.to_string(),
            line: line_of(assertion),
            message:
                "type assertion without the comma-ok form panics if the type differs — use `v, ok := x.(T)` or a type switch"
                    .to_string(),
        });
    }
    findings
}

/// True if the assertion sits inside a switch case, where the author has already
/// discriminated on the value.
///
/// Covers both a type switch — where Go itself proves the type — and a switch on
/// a tag field, where the invariant is the author's. The second cannot be proven
/// by this analysis, which is the point: the author knows something the detector
/// does not, and saying otherwise is noise.
fn assertion_is_discriminated(assertion: Node) -> bool {
    let mut node = assertion;
    while let Some(parent) = node.parent() {
        match parent.kind() {
            "expression_case" | "type_case" | "default_case" => return true,
            // Stop at the function boundary: a switch elsewhere in the function
            // says nothing about this expression.
            "function_declaration" | "method_declaration" | "func_literal" => return false,
            _ => node = parent,
        }
    }
    false
}

/// True if the asserted type is one of the enclosing function's type parameters.
///
/// `p.pool.Get().(T)` in a `Pool[T]` can only yield a T; the container is typed.
fn assertion_targets_type_parameter(assertion: Node, source: &[u8]) -> bool {
    let Some(target) = assertion.child_by_field_name("type") else {
        return false;
    };
    let target_name = node_text(target, source);

    let mut node = assertion;
    while let Some(parent) = node.parent() {
        if matches!(parent.kind(), "function_declaration" | "method_declaration") {
            // Type parameters of the function itself, and of its receiver.
            for field in ["type_parameters", "receiver"] {
                if let Some(params) = parent.child_by_field_name(field)
                    && node_text(params, source).contains(target_name)
                {
                    return true;
                }
            }
            return false;
        }
        node = parent;
    }
    false
}

/// True if the assertion is the whole right-hand side of a two-value assignment,
/// which is the safe `v, ok := x.(T)` form.
///
/// Both sides have to be counted. `s, n = v.(string), g()` also has two targets,
/// but the assertion supplies only one of them and still panics on a type
/// mismatch — so testing the left alone marked every parallel assignment safe.
fn assertion_has_ok_binding(assertion: Node) -> bool {
    let mut node = assertion;
    // The assertion sits inside an expression_list on the right of the assignment.
    while let Some(parent) = node.parent() {
        match parent.kind() {
            "assignment_statement" | "short_var_declaration" => {
                let targets = parent
                    .child_by_field_name("left")
                    .map(|left| left.named_child_count())
                    .unwrap_or(0);
                let values = parent
                    .child_by_field_name("right")
                    .map(|right| right.named_child_count())
                    .unwrap_or(0);
                return targets == 2 && values == 1;
            }
            "expression_list" => node = parent,
            _ => return false,
        }
    }
    false
}

/// True if the enclosing function shows the goroutine's lifetime being managed.
///
/// Looks for the mechanisms Go actually uses: a done or quit channel, a context,
/// a WaitGroup, or an errgroup. The signal is deliberately loose — this decides
/// whether to stay quiet, so a false match costs a missed finding rather than a
/// wrong one.
fn goroutine_lifetime_is_managed(go_node: Node, source: &[u8]) -> bool {
    // Walk out to the enclosing function and read its text.
    let mut node = go_node;
    let enclosing = loop {
        match node.parent() {
            Some(parent) => {
                if matches!(
                    parent.kind(),
                    "function_declaration" | "method_declaration" | "func_literal"
                ) {
                    break parent;
                }
                node = parent;
            }
            None => return false,
        }
    };

    let text = node_text(enclosing, source);
    // Deliberately narrow. An earlier list included "context." and "ctx", which
    // matched `context.Background()` — the opposite of a managed lifetime — and
    // silenced a genuine finding in this repository's own fixture. A marker here
    // must name a mechanism that actually stops a goroutine.
    const MANAGED: &[&str] = &[
        "errgroup",
        "sync.WaitGroup",
        "wg.Add",
        "wg.Wait",
        "ctx.Done()",
        "<-done",
        "done <-",
        "close(done",
        ".done",
        "quit",
        "cancel()",
    ];
    MANAGED.iter().any(|m| text.contains(m))
}

/// Remedy reported for a bare `go` statement.
///
/// Naming the panic consequence is what makes this finding land: the previous
/// wording recommended errgroup, which propagates panics rather than containing
/// them, so following the advice left the bug in place.
const NAKED_GOROUTINE_MESSAGE: &str = "bare 'go' statement — an unrecovered panic in the goroutine body crashes the whole process \
(errgroup propagates panics, it does not contain them): add a recover boundary inside the goroutine \
and tie its lifetime to a context";

/// Detect bare `go` statements outside of server lifecycle methods
/// (Run, Start, ListenAndServe, Serve). Naked goroutines lack error propagation
/// and lifecycle management.
fn detect_naked_goroutines<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    let server_methods = ["Run", "Start", "ListenAndServe", "Serve"];

    // Collect line ranges of server lifecycle function bodies to exclude.
    let mut excluded_ranges: Vec<(usize, usize)> = Vec::new();
    for i in 0..root.named_child_count() {
        let node = match root.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        let kind = node.kind();
        if kind != "function_declaration" && kind != "method_declaration" {
            continue;
        }
        let name_node = match node.child_by_field_name("name") {
            Some(n) => n,
            None => continue,
        };
        let name = node_text(name_node, source);
        if server_methods.contains(&name)
            && let Some(body) = node.child_by_field_name("body")
        {
            excluded_ranges.push((body.start_position().row, body.end_position().row));
        }
    }

    let mut findings = Vec::new();
    let mut go_nodes: Vec<Node> = Vec::new();
    collect_nodes(root, "go_statement", &mut go_nodes);

    for go_node in go_nodes {
        let row = go_node.start_position().row;
        let inside_server = excluded_ranges
            .iter()
            .any(|(start, end)| row >= *start && row <= *end);
        // A goroutine whose lifetime the surrounding code visibly manages is not
        // "naked". `go s.flushLoop()` in a type that owns a done channel is tied
        // to that channel — the advice to tie its lifetime is already taken, in a
        // form this analysis cannot see. 91 findings across expert libraries were
        // of that shape, and the remaining half of the advice — a recover in every
        // goroutine — is one most Go teams decline (INV-005).
        if !inside_server && !goroutine_lifetime_is_managed(go_node, source) {
            findings.push(DetFinding {
                detector: "naked_goroutine",
                file: file.to_string(),
                line: line_of(go_node),
                // Must name the panic consequence: recommending errgroup alone
                // pointed at no working fix, because errgroup propagates panics
                // rather than recovering them. Kept in sync with
                // checker.nakedGoroutineMessage on the Go side.
                message: NAKED_GOROUTINE_MESSAGE.to_string(),
            });
        }
    }

    findings
}

/// Detect `if err != nil` blocks with an empty body or `return nil` (swallowed errors).
fn detect_swallowed_errors<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    let mut if_nodes: Vec<Node> = Vec::new();
    collect_nodes(root, "if_statement", &mut if_nodes);

    let mut findings = Vec::new();

    for if_node in if_nodes {
        let cond = match if_node.child_by_field_name("condition") {
            Some(c) => c,
            None => continue,
        };
        if !is_err_neq_nil(cond, source) {
            continue;
        }

        let body = match if_node.child_by_field_name("consequence") {
            Some(b) => b,
            None => continue,
        };

        let stmt_count = body
            .named_children(&mut body.walk())
            .filter(|n| n.is_named())
            .count();

        if stmt_count == 0 {
            findings.push(DetFinding {
                detector: "swallowed_error",
                file: file.to_string(),
                line: line_of(if_node),
                message: "error checked but silently discarded — handle, wrap, or log it"
                    .to_string(),
            });
        } else if stmt_count == 1 {
            // Check for `return nil`
            if let Some(stmt) = body.named_child(0)
                && stmt.kind() == "return_statement"
            {
                let mut exprs: Vec<Node> = Vec::new();
                collect_nodes(stmt, "nil", &mut exprs);
                // count named children of return_statement (the expressions)
                let ret_exprs: Vec<_> = stmt.named_children(&mut stmt.walk()).collect();
                if ret_exprs.len() == 1 && ret_exprs[0].kind() == "nil" {
                    findings.push(DetFinding {
                        detector: "swallowed_error",
                        file: file.to_string(),
                        line: line_of(if_node),
                        message:
                            "error checked but return nil discards it — propagate or wrap the error"
                                .to_string(),
                    });
                }
            }
        }
    }

    findings
}

/// Detect `context.Background()` passed to a downstream call where a request
/// context is in scope.
///
/// The risk is that a caller's cancellation and deadline are dropped: the
/// request was cancelled or timed out, and the downstream call carries on. That
/// is only reachable where there was a request context to use (INV-005), so a
/// call is reported when `context.Background()` is an argument to another call
/// inside a function, method or function literal — or a function literal nested
/// in one — with a named parameter of type `*http.Request` or
/// `context.Context`.
///
/// This replaced a package-path gate that matched "handler", "controller",
/// "adapter", "transport" or "api" anywhere in the path. That reported `main()`
/// in `api/cmd`, CLI commands in an `mcpadapter` package and anything under
/// `rapid` or `capital`, none of which had a request to drop, and it missed a
/// handler in a package named `web`. Scope decides it now, whatever the package
/// is called; the exemptions below are what made scope precise enough to stand
/// without the gate on the ADR-012 corpus.
fn detect_context_background<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    let mut call_nodes: Vec<Node> = Vec::new();
    collect_nodes(root, "call_expression", &mut call_nodes);

    call_nodes
        .into_iter()
        .filter(|call| is_context_background_call(*call, source))
        .filter(|call| is_call_argument(*call))
        .filter(|call| !is_exempt_background(*call, source))
        .filter_map(|call| {
            let in_scope = request_context_in_scope(call, source)?;
            Some(DetFinding {
                detector: "context_background_in_handler",
                file: file.to_string(),
                line: line_of(call),
                message: in_scope.message(),
            })
        })
        .collect()
}

/// A request context reachable from a `context.Background()` call.
enum RequestContext<'s> {
    /// A `*http.Request` parameter, by name.
    Request(&'s str),
    /// A `context.Context` parameter, by name.
    Context(&'s str),
}

impl RequestContext<'_> {
    fn message(&self) -> String {
        match self {
            RequestContext::Request(r) => format!(
                "context.Background() with request {r} in scope drops its cancellation and deadline — use {r}.Context()"
            ),
            RequestContext::Context(ctx) => format!(
                "context.Background() with {ctx} in scope drops the caller's cancellation and deadline — pass {ctx}"
            ),
        }
    }
}

/// `context.Background()` handed straight to another call. Compared
/// (`ctx != context.Background()`), assigned as a nil fallback, or returned, it
/// reaches nothing downstream, so there is no cancellation to drop.
fn is_call_argument(call: Node) -> bool {
    call.parent().is_some_and(|args| {
        args.kind() == "argument_list"
            && args
                .parent()
                .is_some_and(|outer| outer.kind() == "call_expression")
    })
}

/// The nearest request context in scope at `node`: a parameter of the
/// enclosing function, method or function literal, or of any function that
/// encloses that one.
///
/// None when the call is reached through a `defer` statement, a `go`
/// statement or an `if err != nil` body first. Cleanup (rollback, close,
/// unlock) must run after the caller's context is cancelled, which is exactly
/// when using it would fail; a goroutine outlives the call that started it, and
/// a request context is cancelled when the handler returns. Detaching is
/// correct in all three.
fn request_context_in_scope<'s>(node: Node, source: &'s [u8]) -> Option<RequestContext<'s>> {
    let mut current = node.parent();
    while let Some(n) = current {
        match n.kind() {
            "defer_statement" | "go_statement" => return None,
            "block" if is_error_branch(n, source) => return None,
            "function_declaration" | "method_declaration" | "func_literal" => {
                if let Some(found) = n
                    .child_by_field_name("parameters")
                    .and_then(|params| request_parameter(params, source))
                {
                    return Some(found);
                }
            }
            _ => {}
        }
        current = n.parent();
    }
    None
}

/// The body of `if err != nil { ... }`. Cleanup there runs after a failure the
/// caller's context may have caused (cancelled, deadline passed), so a fresh
/// context is what lets it run at all.
fn is_error_branch(block: Node, source: &[u8]) -> bool {
    block.parent().is_some_and(|stmt| {
        stmt.kind() == "if_statement"
            && stmt
                .child_by_field_name("consequence")
                .is_some_and(|c| c.id() == block.id())
            && stmt
                .child_by_field_name("condition")
                .is_some_and(|cond| is_err_neq_nil(cond, source))
    })
}

/// The first named `*http.Request` or `context.Context` parameter in a
/// parameter list. A parameter that is unnamed or named `_` is skipped: the
/// signature already says the context is deliberately ignored, usually to
/// satisfy an interface, and there is no name to point the reader at.
fn request_parameter<'s>(params: Node, source: &'s [u8]) -> Option<RequestContext<'s>> {
    let mut cursor = params.walk();
    for decl in params.named_children(&mut cursor) {
        if decl.kind() != "parameter_declaration" {
            continue;
        }
        let ty = decl
            .child_by_field_name("type")
            .map(|t| node_text(t, source))
            .unwrap_or("");
        let mut names = decl.walk();
        let name = decl
            .children_by_field_name("name", &mut names)
            .map(|n| node_text(n, source))
            .find(|n| *n != "_");
        match (ty, name) {
            ("*http.Request", Some(n)) => return Some(RequestContext::Request(n)),
            ("context.Context", Some(n)) => return Some(RequestContext::Context(n)),
            _ => {}
        }
    }
    None
}

/// `context.Background()` inside the arguments of a call that detaches on
/// purpose or does not care about cancellation:
///
/// - `context.WithTimeout`, `WithDeadline`, `WithCancel`, `WithValue`, ...:
///   a context deliberately derived from the root (a bounded shutdown, a
///   listener that must outlive the call, an OAuth refresh);
/// - a setup call (`Connect`, `Open`, `Dial`, ...), which creates a resource
///   that outlives the request;
/// - a logging call, where the context carries values, not cancellation.
fn is_exempt_background(call: Node, source: &[u8]) -> bool {
    let mut current = call.parent();
    while let Some(n) = current {
        if n.kind() == "argument_list"
            && let Some(outer) = n.parent()
            && outer.kind() == "call_expression"
        {
            let fn_text = outer
                .child_by_field_name("function")
                .map(|f| node_text(f, source))
                .unwrap_or("");
            if fn_text.starts_with("context.With") || is_init_call(fn_text) || is_log_call(fn_text)
            {
                return true;
            }
        }
        current = n.parent();
    }
    false
}

/// A call to a logger method, recognised by its method name: `Printf`,
/// `Info`, `ErrorContext`, `LogAttrs` and the like.
fn is_log_call(fn_text: &str) -> bool {
    const LOG_METHODS: &[&str] = &[
        "Print", "Printf", "Println", "Log", "Logf", "LogAttrs", "Debug", "Debugf", "Info",
        "Infof", "Warn", "Warnf", "Error", "Errorf",
    ];
    let method = fn_text.rsplit('.').next().unwrap_or(fn_text);
    let base = method.strip_suffix("Context").unwrap_or(method);
    fn_text.contains('.') && LOG_METHODS.contains(&base)
}

/// Detect SQL string concatenation (injection risk).
fn detect_sql_concatenation<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    // Concatenating a string that happens to contain an English word is not SQL
    // injection. The keywords below are ordinary vocabulary — select, delete,
    // from, where, update — so matching them alone fired on prose in a project
    // with no database, no driver and no query anywhere, at error severity,
    // which fails the build and cannot be fixed in the code because there is no
    // query to parameterise.
    //
    // So the file has to give some reason to believe SQL is involved before any
    // of this runs. A file that builds a query string and hands it to a helper
    // in another file is missed as a result: a deliberate false negative,
    // because an unfixable error-severity false positive costs more than an
    // occasional miss.
    let mut bin_nodes: Vec<Node> = Vec::new();
    collect_nodes(root, "binary_expression", &mut bin_nodes);

    let mut findings = Vec::new();

    for bin_node in bin_nodes {
        // Only top-level + expressions (avoid duplicates from nested binary exprs).
        let op = bin_node
            .child_by_field_name("operator")
            .map(|n| node_text(n, source))
            .unwrap_or("");
        if op != "+" {
            continue;
        }

        // Skip if parent is also a binary + expression (we'll catch the root).
        if let Some(parent) = bin_node.parent()
            && parent.kind() == "binary_expression"
            && let Some(pop) = parent.child_by_field_name("operator")
            && node_text(pop, source) == "+"
        {
            continue;
        }

        if binary_contains_sql_statement(bin_node, source) {
            findings.push(DetFinding {
                detector: "sql_concatenation",
                file: file.to_string(),
                line: line_of(bin_node),
                message:
                    "SQL string concatenation detected — use parameterized queries to prevent injection"
                        .to_string(),
            });
        }
    }

    findings
}

/// True if `call`'s result is bound to something that names a row identity.
///
/// Walks out to the first binding context and decides there, rather than
/// scanning for things to exclude: a value composed into a larger expression or
/// passed as an argument is not a key, and stopping at the binding is what keeps
/// `fmt.Sprintf("%s/%s", dir, uuid.New())` from being read as one.
fn uuid_is_bound_to_identity(call: Node, source: &[u8]) -> bool {
    let mut node = call;
    while let Some(parent) = node.parent() {
        match parent.kind() {
            // ID: uuid.New() — a keyed field in a struct literal.
            "keyed_element" => {
                return parent
                    .named_child(0)
                    .is_some_and(|key| names_a_row_identity(node_text(key, source)));
            }
            // userID := uuid.New() / u.ID = uuid.New()
            "short_var_declaration" | "assignment_statement" => {
                let Some(left) = parent.child_by_field_name("left") else {
                    return false;
                };
                for i in 0..left.named_child_count() {
                    let Some(target) = left.named_child(i) else {
                        continue;
                    };
                    let text = node_text(target, source);
                    // u.ID -> ID: the field carries the meaning, not the receiver.
                    let tail = text.rsplit('.').next().unwrap_or(text);
                    if names_a_row_identity(tail) {
                        return true;
                    }
                }
                return false;
            }
            // An argument, or an operand of a wider expression: this is composing
            // a value — a path, a file name, a log line — not keying a row.
            "argument_list" | "binary_expression" => return false,
            // Reached the top without a binding.
            "function_declaration" | "method_declaration" | "source_file" => return false,
            _ => node = parent,
        }
    }
    false
}

/// True if an identifier names a database row identity.
///
/// Request, trace, correlation and span IDs are identifiers too, and UUIDv4 is
/// the right choice for them: they are not indexed primary keys, so the
/// fragmentation this detector warns about does not apply.
fn names_a_row_identity(name: &str) -> bool {
    let lower = name.to_lowercase();
    for transient in [
        "request",
        "trace",
        "correlation",
        "span",
        "session",
        "idempotency",
    ] {
        if lower.contains(transient) {
            return false;
        }
    }
    lower == "id" || lower.ends_with("id") || lower.ends_with("uuid") || lower.ends_with("key")
}

/// Detect `uuid.New()` / `uuid.NewString()` — suggests UUIDv7 for DB primary keys.
fn detect_uuid_v4_as_key<'a>(root: Node<'a>, source: &[u8], file: &str) -> Vec<DetFinding> {
    // UUIDv4 is fine for request IDs.
    let base = file.split('/').next_back().unwrap_or(file).to_lowercase();
    if base.contains("requestid") || base.contains("request_id") {
        return vec![];
    }

    let mut call_nodes: Vec<Node> = Vec::new();
    collect_nodes(root, "call_expression", &mut call_nodes);

    let mut findings = Vec::new();
    for call in call_nodes {
        let fn_text = call
            .child_by_field_name("function")
            .map(|f| node_text(f, source))
            .unwrap_or("");
        if fn_text == "uuid.New" || fn_text == "uuid.NewString" {
            // The detector is named "as_key" and never established the value was
            // one. Every `uuid.New()` was reported, including the two ways a UUID
            // is routinely used as a *name*: composing a storage path with
            // fmt.Sprintf, and building a filename by concatenation. Index
            // fragmentation is the risk being named, and it is only reachable if
            // the value reaches a key (INV-005). Corpus: 7 findings, 5 bound to
            // an ID field and 2 building file names.
            if !uuid_is_bound_to_identity(call, source) {
                continue;
            }
            findings.push(DetFinding {
                detector: "uuid_v4_as_key",
                file: file.to_string(),
                line: line_of(call),
                message: format!(
                    "{}() generates UUIDv4 (random) — use UUIDv7 for database primary keys to avoid index fragmentation",
                    fn_text
                ),
            });
        }
    }

    findings
}

/// Detect HTTP handlers with > 40 statements (fat handlers should delegate to services).
fn detect_fat_handlers<'a>(
    root: Node<'a>,
    source: &[u8],
    file: &str,
    pkg_path: &str,
) -> Vec<DetFinding> {
    if !is_handler_package(pkg_path) {
        return vec![];
    }

    let mut findings = Vec::new();

    for i in 0..root.named_child_count() {
        let node = match root.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        let kind = node.kind();
        if kind != "function_declaration" && kind != "method_declaration" {
            continue;
        }
        if !is_http_handler_func(node, source) {
            continue;
        }
        let body = match node.child_by_field_name("body") {
            Some(b) => b,
            None => continue,
        };
        let stmts = count_all_statements(body);
        if stmts > 40 {
            let name_node = node.child_by_field_name("name");
            let name = name_node
                .map(|n| node_text(n, source))
                .unwrap_or("<anonymous>");
            findings.push(DetFinding {
                detector: "fat_handler",
                file: file.to_string(),
                line: line_of(node),
                message: format!(
                    "handler {} has {} statements — extract business logic to a service layer",
                    name, stmts
                ),
            });
        }
    }

    findings
}

/// Count exported top-level symbols (functions, types, vars, consts).
fn count_exported_symbols(root: Node, source: &[u8]) -> u32 {
    let mut count = 0u32;

    for i in 0..root.named_child_count() {
        let node = match root.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        match node.kind() {
            "function_declaration" | "method_declaration" => {
                if let Some(name) = node.child_by_field_name("name") {
                    let text = node_text(name, source);
                    if is_exported(text) {
                        count += 1;
                    }
                }
            }
            "type_declaration" => {
                for j in 0..node.named_child_count() {
                    if let Some(spec) = node.named_child(j)
                        && spec.kind() == "type_spec"
                        && let Some(name) = spec.child_by_field_name("name")
                        && is_exported(node_text(name, source))
                    {
                        count += 1;
                    }
                }
            }
            "var_declaration" | "const_declaration" => {
                count_exported_in_decl(node, source, &mut count);
            }
            _ => {}
        }
    }

    count
}

fn count_exported_in_decl(decl: Node, source: &[u8], count: &mut u32) {
    let spec_kind = if decl.kind() == "var_declaration" {
        "var_spec"
    } else {
        "const_spec"
    };
    for i in 0..decl.named_child_count() {
        let spec = match decl.named_child(i) {
            Some(n) => n,
            None => continue,
        };
        if spec.kind() != spec_kind {
            continue;
        }
        for j in 0..spec.named_child_count() {
            if let Some(child) = spec.named_child(j)
                && child.kind() == "identifier"
                && is_exported(node_text(child, source))
            {
                *count += 1;
            }
        }
    }
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

fn node_text<'a>(node: Node, source: &'a [u8]) -> &'a str {
    node.utf8_text(source).unwrap_or("")
}

fn line_of(node: Node) -> u32 {
    (node.start_position().row + 1) as u32
}

/// Collect all descendant nodes with the given kind.
fn collect_nodes<'a>(root: Node<'a>, kind: &str, out: &mut Vec<Node<'a>>) {
    if root.kind() == kind {
        out.push(root);
    }
    for i in 0..root.child_count() {
        if let Some(child) = root.child(i) {
            collect_nodes(child, kind, out);
        }
    }
}

fn is_mutable_type_kind(kind: &str) -> bool {
    matches!(
        kind,
        "map_type" | "slice_type" | "array_type" | "channel_type" | "pointer_type_expression"
    )
}

fn contains_mutable_value(node: Node, source: &[u8]) -> bool {
    match node.kind() {
        "composite_literal" => true,
        "call_expression" => {
            let fn_text = node
                .child_by_field_name("function")
                .map(|f| node_text(f, source))
                .unwrap_or("");
            fn_text == "make"
        }
        "expression_list" => {
            for i in 0..node.named_child_count() {
                if let Some(child) = node.named_child(i)
                    && contains_mutable_value(child, source)
                {
                    return true;
                }
            }
            false
        }
        _ => false,
    }
}

/// Count all statement nodes recursively within a block (mirrors Go's ast.Inspect counter).
fn count_all_statements(node: Node) -> usize {
    const STMT_KINDS: &[&str] = &[
        "expression_statement",
        "return_statement",
        "if_statement",
        "for_statement",
        "range_statement",
        "switch_statement",
        "type_switch_statement",
        "select_statement",
        "go_statement",
        "defer_statement",
        "var_declaration",
        "short_var_declaration",
        "assignment_statement",
        "inc_statement",
        "dec_statement",
        "send_statement",
        "labeled_statement",
        "break_statement",
        "continue_statement",
        "goto_statement",
        "fallthrough_statement",
        "const_declaration",
        "type_declaration",
    ];

    let mut count = 0usize;
    if STMT_KINDS.contains(&node.kind()) {
        count += 1;
    }
    for i in 0..node.child_count() {
        if let Some(child) = node.child(i) {
            count += count_all_statements(child);
        }
    }
    count
}

fn has_heavy_side_effects(body: Node, source: &[u8]) -> bool {
    let heavy = [
        "http.Get",
        "http.Post",
        "http.Do",
        "sql.Open",
        "pgx.Connect",
        "mongo.Connect",
        "os.Open",
        "os.Create",
        "os.ReadFile",
        "net.Dial",
        "net.Listen",
    ];

    let mut call_nodes: Vec<Node> = Vec::new();
    collect_nodes(body, "call_expression", &mut call_nodes);

    for call in call_nodes {
        let fn_text = call
            .child_by_field_name("function")
            .map(|f| node_text(f, source))
            .unwrap_or("");
        if heavy.iter().any(|h| fn_text.contains(h)) {
            return true;
        }
    }
    false
}

/// Returns true if the condition is `err != nil` or `nil != err`.
fn is_err_neq_nil(cond: Node, source: &[u8]) -> bool {
    if cond.kind() != "binary_expression" {
        return false;
    }
    let op = cond
        .child_by_field_name("operator")
        .map(|n| node_text(n, source))
        .unwrap_or("");
    if op != "!=" {
        return false;
    }
    let left = cond
        .child_by_field_name("left")
        .map(|n| node_text(n, source))
        .unwrap_or("");
    let right = cond
        .child_by_field_name("right")
        .map(|n| node_text(n, source))
        .unwrap_or("");

    (left == "err" && right == "nil") || (left == "nil" && right == "err")
}

fn is_context_background_call(call: Node, source: &[u8]) -> bool {
    let fn_text = call
        .child_by_field_name("function")
        .map(|f| node_text(f, source))
        .unwrap_or("");
    fn_text == "context.Background"
}

fn is_handler_package(pkg_path: &str) -> bool {
    pkg_path.contains("handler")
        || pkg_path.contains("controller")
        || pkg_path.contains("adapter")
        || pkg_path.contains("transport")
        || pkg_path.contains("api")
}

fn is_init_call(fn_name: &str) -> bool {
    const INIT_SUFFIXES: &[&str] = &[
        "Fetch",
        "Connect",
        "Open",
        "Dial",
        "Init",
        "Listen",
        "Setup",
        "Configure",
    ];
    INIT_SUFFIXES
        .iter()
        .any(|s| fn_name.ends_with(s) || fn_name.ends_with(&format!(".{}", s)))
}

/// True if the concatenation contains a literal written as a SQL statement.
///
/// The evidence belongs to the expression, not the file. A file-scoped check —
/// "does this file import a driver, or mention SQL anywhere" — meant one genuine
/// query literal made every unrelated concatenation in the same file suspect: an
/// audit tool holding `"INSERT INTO ... VALUES"` as data reported
/// `id + ": absent from canonical inventory"` as SQL injection.
///
/// The shape is matched case-sensitively, in the upper case Go codebases use for
/// SQL keywords by convention. That is what separates a query from a sentence:
/// `"SELECT * FROM orders WHERE id="` is one, `"select the rows from "` is the
/// other, and no amount of surrounding context distinguishes them.
///
/// A codebase writing lower-case SQL is missed. That is the accepted cost —
/// a missed finding against an unfixable false positive that fails a build
/// (INV-005).
fn binary_contains_sql_statement(node: Node, source: &[u8]) -> bool {
    match node.kind() {
        "interpreted_string_literal" | "raw_string_literal" => {
            is_sql_statement(node_text(node, source))
        }
        "binary_expression" => {
            let left = node.child_by_field_name("left");
            let right = node.child_by_field_name("right");
            left.is_some_and(|n| binary_contains_sql_statement(n, source))
                || right.is_some_and(|n| binary_contains_sql_statement(n, source))
        }
        _ => false,
    }
}

/// True if the text reads as a SQL statement rather than prose.
fn is_sql_statement(text: &str) -> bool {
    // Paired keywords, in statement order.
    const SHAPES: &[(&str, &str)] = &[
        ("SELECT ", " FROM "),
        ("DELETE ", " FROM "),
        ("UPDATE ", " SET "),
        ("INSERT ", " INTO "),
    ];
    for (head, tail) in SHAPES {
        if let Some(at) = text.find(head)
            && text[at..].contains(tail)
        {
            return true;
        }
    }
    // And the forms with no gap between the words.
    text.contains("DELETE FROM ") || text.contains("INSERT INTO ") || text.contains("SELECT * FROM")
}

fn is_exported(name: &str) -> bool {
    name.chars()
        .next()
        .map(|c| c.is_uppercase())
        .unwrap_or(false)
}

/// Returns true if the function/method has (http.ResponseWriter, *http.Request) params.
fn is_http_handler_func(node: Node, source: &[u8]) -> bool {
    let params = match node.child_by_field_name("parameters") {
        Some(p) => p,
        None => return false,
    };

    let params_text = node_text(params, source);
    params_text.contains("ResponseWriter") && params_text.contains("Request")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn parse(src: &str) -> tree_sitter::Tree {
        let mut parser = Parser::new();
        parser
            .set_language(&tree_sitter_go::LANGUAGE.into())
            .expect("tree-sitter-go language load failed");
        parser.parse(src, None).expect("parse failed")
    }

    /// Mirrors checker.TestDetectNilMapWrite: writing to a map that was declared
    /// but never allocated panics at runtime.
    /// An unexported package-level table that is never mutated is not global
    /// mutable state, and saying it is costs the whole report.
    ///
    /// Go has no const map or const slice, so `var x = map[K]V{...}` is the only
    /// way to express a lookup table. Flagging it reports a construct the
    /// language forces on you, and recommends dependency injection, which makes
    /// a static table worse. On verikt's own codebase this fired 22 times and 21
    /// were tables nothing ever wrote to — a detector wrong 21 times in 22
    /// teaches people to skim the section it appears in.
    ///
    /// Exported stays a finding whatever this file shows: another package can
    /// mutate it and this analysis cannot see other packages. Absence of
    /// mutation is only evidence when nobody else can reach the variable.
    /// SQL concatenation needs evidence of SQL, not an English word.
    ///
    /// The check uppercased every concatenated string literal and looked for
    /// "SELECT ", "DELETE ", "FROM " and friends as substrings, so ordinary prose
    /// fired it. Found by a project with no database, no driver and no query
    /// anywhere: a variable named `where` and a sentence containing "delete the
    /// block" produced two error-severity findings, which fail the build and
    /// cannot be fixed in the code — there is no query to parameterise. The only
    /// escapes were a waiver or rewording English to avoid SQL keywords.
    ///
    /// A finding fires now when the file gives some reason to believe SQL is
    /// involved: it imports a database package, or it calls something that
    /// executes a query. That misses a file that builds a query string and hands
    /// it to a helper elsewhere — a deliberate false negative, on the reasoning
    /// that an unfixable error-severity false positive costs more.
    #[test]
    fn sql_concatenation_needs_evidence_of_sql() {
        let cases: Vec<(&str, &str, usize)> = vec![
            // The dogfood repro, verbatim in shape.
            (
                "prose containing delete, no database anywhere",
                "package p\n\nfunc Check(where string, problems []string) []string {\n\treturn append(problems, where+\": names no capability, so it decides nothing - delete the block\")\n}\n",
                0,
            ),
            (
                "prose containing select and from",
                "package p\n\nfunc Describe(table string) string {\n\treturn \"select the rows from \" + table + \" that changed\"\n}\n",
                0,
            ),
            // Real SQL, in a file that clearly does SQL.
            (
                "concatenated query in a file importing database/sql",
                "package p\n\nimport \"database/sql\"\n\nfunc Find(db *sql.DB, id string) (*sql.Rows, error) {\n\treturn db.Query(\"SELECT * FROM users WHERE id = '\" + id + \"'\")\n}\n",
                1,
            ),
            // Injected handle, no direct database import, but it executes a query.
            (
                "concatenated query passed to Query on an injected handle",
                "package p\n\ntype execer interface{ Query(string) error }\n\nfunc Find(db execer, id string) error {\n\treturn db.Query(\"SELECT * FROM users WHERE id = '\" + id + \"'\")\n}\n",
                1,
            ),
            (
                "concatenated query with Exec",
                "package p\n\nimport \"database/sql\"\n\nfunc Del(db *sql.DB, id string) error {\n\t_, err := db.Exec(\"DELETE FROM users WHERE id = '\" + id + \"'\")\n\treturn err\n}\n",
                1,
            ),
            // Parameterised: no concatenation, nothing to report.
            (
                "parameterised query",
                "package p\n\nimport \"database/sql\"\n\nfunc Find(db *sql.DB, id string) (*sql.Rows, error) {\n\treturn db.Query(\"SELECT * FROM users WHERE id = ?\", id)\n}\n",
                0,
            ),
        ];

        for (name, src, want) in cases {
            let tree = parse(src);
            let findings = detect_sql_concatenation(tree.root_node(), src.as_bytes(), "test.go");
            let msgs: Vec<u32> = findings.iter().map(|f| f.line).collect();
            assert_eq!(findings.len(), want, "{name}: lines {msgs:?}\n{src}");
        }
    }

    /// Run the two-pass exactly as the driver does: collect candidates and every
    /// write across all files, then gate one against the other.
    ///
    /// Files are given as (package, path, source) so the cross-package cases are
    /// expressible — which is the whole point, since the write that proves a
    /// table is state is usually not in the file that declares it.
    /// (package, path, source) for one file in a multi-file case.
    type SourceFile<'a> = (&'a str, &'a str, &'a str);
    /// (case name, files, expected "file:name" findings).
    type GlobalCase<'a> = (&'a str, Vec<SourceFile<'a>>, Vec<&'a str>);

    fn global_mutable_findings(files: &[SourceFile<'_>]) -> Vec<String> {
        let mut candidates: Vec<GlobalCandidate> = Vec::new();
        let mut mutations = MutationIndex::default();

        let trees: Vec<_> = files.iter().map(|(_, _, src)| parse(src)).collect();
        for ((pkg, path, src), tree) in files.iter().zip(&trees) {
            let bytes = src.as_bytes();
            candidates.extend(collect_global_mutable_candidates(
                tree.root_node(),
                bytes,
                path,
                pkg,
            ));
            collect_mutation_targets(tree.root_node(), bytes, pkg, &mut mutations);
        }

        candidates
            .iter()
            .filter(|c| c.mutated_in_own_file || mutations.mutates(&c.pkg, &c.name))
            .map(|c| format!("{}:{}", c.file, c.name))
            .collect()
    }

    /// A `var` holding a composite literal is a lookup table until something
    /// writes to it. Go has no const map or const slice, so the declaration is
    /// forced on the author, and "use dependency injection" is bad advice for
    /// static data (INV-005).
    ///
    /// Exportedness used to stand in for the write. That made every exported
    /// table a finding: across six real repositories the detector produced five
    /// and all five were static tables — DDDSectionOrder, BookRegistry,
    /// PreservedCanarySemantics, KnownDetectors, AllPassageTypes. The evidence
    /// the detector actually needs is a write, and a write is usually in another
    /// file, which is why deciding this per file could not work.
    #[test]
    fn global_mutable_state_requires_evidence_of_a_write() {
        let cases: Vec<GlobalCase<'_>> = vec![
            (
                "unexported table, never written",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar lookup = map[string]string{\"a\": \"b\"}\n\nfunc Get(k string) string { return lookup[k] }\n",
                )],
                vec![],
            ),
            (
                "exported table, never written anywhere",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar Lookup = map[string]string{\"a\": \"b\"}\n",
                )],
                vec![],
            ),
            (
                "exported slice, never written anywhere",
                vec![("p", "p.go", "package p\n\nvar Order = []string{\"a\"}\n")],
                vec![],
            ),
            (
                "unexported, index-assigned in the same file",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar cache = map[string]int{}\n\nfunc Put(k string, v int) { cache[k] = v }\n",
                )],
                vec!["p.go:cache"],
            ),
            (
                "unexported, reassigned",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar cache = map[string]int{}\n\nfunc Reset() { cache = map[string]int{} }\n",
                )],
                vec!["p.go:cache"],
            ),
            (
                "unexported, deleted from",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar cache = map[string]int{}\n\nfunc Drop(k string) { delete(cache, k) }\n",
                )],
                vec!["p.go:cache"],
            ),
            (
                "unexported, appended to",
                vec![(
                    "p",
                    "p.go",
                    "package p\n\nvar items = []string{}\n\nfunc Add(s string) { items = append(items, s) }\n",
                )],
                vec!["p.go:items"],
            ),
            (
                "exported, written by a sibling file in the same package",
                vec![
                    (
                        "p",
                        "decl.go",
                        "package p\n\nvar Registry = map[string]int{}\n",
                    ),
                    (
                        "p",
                        "write.go",
                        "package p\n\nfunc Put(k string, v int) { Registry[k] = v }\n",
                    ),
                ],
                vec!["decl.go:Registry"],
            ),
            (
                "exported, written by an importing package through a selector",
                vec![
                    (
                        "p",
                        "decl.go",
                        "package p\n\nvar Registry = map[string]int{}\n",
                    ),
                    (
                        "q",
                        "use.go",
                        "package q\n\nfunc Put(k string, v int) { p.Registry[k] = v }\n",
                    ),
                ],
                vec!["decl.go:Registry"],
            ),
            (
                "exported, reassigned wholesale by an importing package",
                vec![
                    (
                        "p",
                        "decl.go",
                        "package p\n\nvar Config = map[string]string{}\n",
                    ),
                    (
                        "q",
                        "use.go",
                        "package q\n\nfunc Init() { p.Config = map[string]string{\"a\": \"b\"} }\n",
                    ),
                ],
                vec!["decl.go:Config"],
            ),
            (
                "a same-named write in an unrelated package is not evidence",
                vec![
                    ("p", "decl.go", "package p\n\nvar Order = []string{\"a\"}\n"),
                    (
                        "q",
                        "other.go",
                        "package q\n\nvar Order = []string{}\n\nfunc Add(s string) { Order = append(Order, s) }\n",
                    ),
                ],
                vec!["other.go:Order"],
            ),
        ];

        for (name, files, want) in cases {
            let mut got = global_mutable_findings(&files);
            got.sort();
            let mut want: Vec<String> = want.iter().map(|s| s.to_string()).collect();
            want.sort();
            assert_eq!(got, want, "{name}");
        }
    }

    /// UUIDv4 fragments a B-tree index, so the risk is real — but only where the
    /// value becomes a key. Every `uuid.New()` used to be reported, which caught
    /// the two ways a UUID is legitimately used as a *name*: an object storage
    /// path built with fmt.Sprintf, and a filename built by concatenation. Both
    /// appeared in one corpus repository (INV-005).
    #[test]
    fn uuid_v4_reported_only_where_it_becomes_a_key() {
        let cases: Vec<(&str, &str, usize)> = vec![
            (
                "struct literal ID field",
                "package p\n\nfunc New() *User {\n\treturn &User{ID: uuid.New(), Email: \"a\"}\n}\n",
                1,
            ),
            (
                "assigned to an ID-suffixed variable",
                "package p\n\nfunc h() {\n\tuserID := uuid.New()\n\t_ = userID\n}\n",
                1,
            ),
            (
                "assigned to a struct field named ID",
                "package p\n\nfunc h(u *User) {\n\tu.ID = uuid.New()\n}\n",
                1,
            ),
            (
                "object storage path built with Sprintf",
                "package p\n\nfunc up() {\n\tobjectPath := fmt.Sprintf(\"%s/%s%s\", dir, uuid.New().String(), ext)\n\t_ = objectPath\n}\n",
                0,
            ),
            (
                "filename built by concatenation",
                "package p\n\nfunc up() {\n\tfilename := uuid.New().String() + ext\n\t_ = filename\n}\n",
                0,
            ),
            (
                "passed straight to a function",
                "package p\n\nfunc h() {\n\tlog.Println(uuid.New())\n}\n",
                0,
            ),
            (
                "a request ID is not a row key",
                "package p\n\nfunc h() {\n\trequestID := uuid.New()\n\t_ = requestID\n}\n",
                0,
            ),
            (
                "a correlation ID is not a row key",
                "package p\n\nfunc h() {\n\tcorrelationID := uuid.New()\n\t_ = correlationID\n}\n",
                0,
            ),
            (
                "NewString bound to a key",
                "package p\n\nfunc h() {\n\ttenantKey := uuid.NewString()\n\t_ = tenantKey\n}\n",
                1,
            ),
        ];

        for (name, src, want) in cases {
            let tree = parse(src);
            let findings = detect_uuid_v4_as_key(tree.root_node(), src.as_bytes(), "entity.go");
            let lines: Vec<u32> = findings.iter().map(|f| f.line).collect();
            assert_eq!(findings.len(), want, "{name}: lines {lines:?}\n{src}");
        }
    }

    #[test]
    fn nil_map_write_cases() {
        let cases: Vec<(&str, &str, usize)> = vec![
            (
                "declared without make, then written",
                "package foo\nfunc f() {\n\tvar m map[string]int\n\tm[\"k\"] = 1\n}\n",
                1,
            ),
            (
                "package-level map written from a function",
                "package foo\nvar registry map[string]int\nfunc r() { registry[\"a\"] = 1 }\n",
                1,
            ),
            (
                "make before the write is safe",
                "package foo\nfunc f() {\n\tvar m map[string]int\n\tm = make(map[string]int)\n\tm[\"k\"] = 1\n}\n",
                0,
            ),
            (
                "composite literal is safe",
                "package foo\nfunc f() {\n\tm := map[string]int{}\n\tm[\"k\"] = 1\n}\n",
                0,
            ),
            (
                "reading a nil map is legal",
                "package foo\nfunc f() int {\n\tvar m map[string]int\n\treturn m[\"k\"]\n}\n",
                0,
            ),
            (
                "slice index write is not a map",
                "package foo\nfunc f() {\n\tvar s []int\n\ts[0] = 1\n}\n",
                0,
            ),
            // Allocation tracking was file-scoped, so an allocation in any
            // function suppressed the bug in every other function. Since m,
            // result and cache are the usual names, the detector was inert in
            // realistic files — it only fired in single-function examples.
            (
                "allocation in another function does not make this write safe",
                "package foo\n\
                 func Safe() map[string]int {\n\tm := make(map[string]int)\n\tm[\"ok\"] = 1\n\treturn m\n}\n\
                 func Bug() map[string]int {\n\tvar m map[string]int\n\tm[\"boom\"] = 1\n\treturn m\n}\n",
                1,
            ),
            (
                "each function keeps its own allocation",
                "package foo\n\
                 func A() {\n\tvar m map[string]int\n\tm = make(map[string]int)\n\tm[\"a\"] = 1\n}\n\
                 func B() {\n\tvar m map[string]int\n\tm = make(map[string]int)\n\tm[\"b\"] = 1\n}\n",
                0,
            ),
            // child_by_field_name returns the first name only, so the second and
            // subsequent variables of a grouped declaration were never tracked.
            (
                "every name in a grouped declaration is tracked",
                "package foo\nfunc f() {\n\tvar a, b map[string]int\n\ta[\"x\"] = 1\n\tb[\"y\"] = 2\n}\n",
                2,
            ),
            // Found in a real project, at error severity: json.Unmarshal
            // allocates the map through the pointer, so the write is safe and
            // the suggested remedy would be a redundant make().
            (
                "address taken, so something unseen may allocate it",
                "package foo\n\nimport \"encoding/json\"\n\nfunc Load(data []byte) error {\n\tvar cfg map[string]any\n\tif err := json.Unmarshal(data, &cfg); err != nil {\n\t\treturn err\n\t}\n\tcfg[\"k\"] = 1\n\treturn nil\n}\n",
                0,
            ),
            (
                "a package-level map allocated in init is safe",
                "package foo\nvar registry map[string]int\nfunc init() { registry = make(map[string]int) }\nfunc r() { registry[\"a\"] = 1 }\n",
                0,
            ),
        ];

        for (name, src, want) in cases {
            let tree = parse(src);
            let findings = detect_nil_map_write(tree.root_node(), src.as_bytes(), "test.go");
            assert_eq!(findings.len(), want, "{name}: got {findings:?}");
        }
    }

    /// Mirrors checker.TestDetectTypeAssertionWithoutOK.
    #[test]
    fn type_assertion_without_ok_cases() {
        let cases: Vec<(&str, &str, usize)> = vec![
            (
                "single-value assertion",
                "package foo\nfunc f(v any) string { return v.(string) }\n",
                1,
            ),
            (
                "two-value form is safe",
                "package foo\nfunc f(v any) string {\n\ts, ok := v.(string)\n\tif !ok { return \"\" }\n\treturn s\n}\n",
                0,
            ),
            (
                "type switch is safe",
                "package foo\nfunc f(v any) string {\n\tswitch t := v.(type) {\n\tcase string:\n\t\treturn t\n\t}\n\treturn \"\"\n}\n",
                0,
            ),
            (
                "assertion as a call argument",
                "package foo\nfunc g(s string) {}\nfunc f(v any) { g(v.(string)) }\n",
                1,
            ),
            (
                "two-value assignment to existing variables is safe",
                "package foo\nfunc f(v any) {\n\tvar s string\n\tvar ok bool\n\ts, ok = v.(string)\n\t_, _ = s, ok\n}\n",
                0,
            ),
            // Two targets alone do not make the comma-ok form: here the second
            // value comes from g(), so the assertion is still single-valued and
            // still panics. Counting only the left-hand side treated every
            // multi-assignment as safe.
            // Reduced from uber-go/zap. The author has discriminated; the
            // detector cannot see it and said so anyway.
            (
                "assertion inside a switch case the author discriminated on",
                "package foo\n\ntype Field struct{ Type int; Interface any }\n\nconst ErrorType = 1\n\nfunc enc(f Field) {\n\tswitch f.Type {\n\tcase ErrorType:\n\t\t_ = f.Interface.(error)\n\t}\n}\n",
                0,
            ),
            (
                "assertion inside a type switch case",
                "package foo\n\nfunc f(v any) {\n\tswitch v.(type) {\n\tcase string:\n\t\t_ = v.(string)\n\t}\n}\n",
                0,
            ),
            (
                "assertion to a receiver type parameter",
                "package foo\n\nimport \"sync\"\n\ntype Pool[T any] struct{ pool sync.Pool }\n\nfunc (p *Pool[T]) Get() T {\n\treturn p.pool.Get().(T)\n}\n",
                0,
            ),
            (
                "assertion to a function type parameter",
                "package foo\n\nfunc Get[T any](v any) T {\n\treturn v.(T)\n}\n",
                0,
            ),
            // Still reported: nothing has established the type.
            (
                "bare assertion outside any switch",
                "package foo\n\nfunc f(v any) string {\n\treturn v.(string)\n}\n",
                1,
            ),
            (
                "parallel assignment is not the comma-ok form",
                "package foo\nfunc g() int { return 0 }\nfunc f(v any) {\n\tvar s string\n\tvar n int\n\ts, n = v.(string), g()\n\t_, _ = s, n\n}\n",
                1,
            ),
        ];

        for (name, src, want) in cases {
            let tree = parse(src);
            let findings =
                detect_type_assertion_without_ok(tree.root_node(), src.as_bytes(), "test.go");
            assert_eq!(findings.len(), want, "{name}: got {findings:?}");
        }
    }

    /// These two detectors existed only in the Go implementation, so the engine
    /// path — the default — silently skipped both. Package paths are
    /// project-relative here, unlike the Go side's full import paths.
    #[test]
    fn domain_importing_adapter_is_reported() {
        let mut pkg_imports = HashMap::new();
        pkg_imports.insert(
            "internal/domain".to_string(),
            vec![
                "fmt".to_string(),
                "example.com/app/adapter/postgres".to_string(),
            ],
        );
        pkg_imports.insert(
            "internal/adapter/postgres".to_string(),
            vec!["example.com/app/internal/domain".to_string()],
        );

        let findings = detect_domain_imports_adapter(&pkg_imports, "example.com/app");

        assert_eq!(findings.len(), 1, "only the inward violation is a finding");
        assert_eq!(findings[0].detector, "domain_imports_adapter");
        assert_eq!(findings[0].file, "internal/domain");
        assert!(findings[0].message.contains("adapter/postgres"));
    }

    /// The module path is a prefix of every first-party import, so testing the
    /// raw import string for markers like "/infra" made the detector fire on
    /// every import in any project whose module name happens to contain one.
    /// `github.com/acme/infra-tools` flagged its own value objects, at error
    /// severity, and this detector had just started running for everyone.
    #[test]
    fn adapter_markers_are_matched_below_the_module_root() {
        let mut pkg_imports = HashMap::new();
        pkg_imports.insert(
            "internal/domain".to_string(),
            vec![
                "github.com/acme/infra-tools/internal/valueobject".to_string(),
                "github.com/acme/infra-tools/internal/adapter/postgres".to_string(),
            ],
        );

        let findings = detect_domain_imports_adapter(&pkg_imports, "github.com/acme/infra-tools");

        let messages: Vec<&str> = findings.iter().map(|f| f.message.as_str()).collect();
        assert_eq!(
            findings.len(),
            1,
            "only the adapter import crosses the layer boundary, got {messages:?}"
        );
        assert!(findings[0].message.contains("adapter/postgres"));
    }

    /// A third-party dependency is not this project's adapter layer, whatever it
    /// is called. Only first-party packages can violate the project's own
    /// dependency direction.
    #[test]
    fn third_party_imports_are_not_adapter_packages() {
        let mut pkg_imports = HashMap::new();
        pkg_imports.insert(
            "internal/domain".to_string(),
            vec![
                "github.com/vendor/handler-kit".to_string(),
                "github.com/vendor/go-repository".to_string(),
                "net/http".to_string(),
            ],
        );

        let findings = detect_domain_imports_adapter(&pkg_imports, "example.com/app");

        assert!(
            findings.is_empty(),
            "third-party imports are not the project's adapters"
        );
    }

    /// A top-level `domain/` package has no leading slash in its relative path;
    /// testing it without normalising would miss the violation entirely.
    #[test]
    fn top_level_domain_package_is_recognised() {
        assert!(is_domain_package("domain"));
        assert!(is_domain_package("internal/core"));
        assert!(is_domain_package("internal/port/http"));
        assert!(!is_domain_package("internal/adapter"));
    }

    #[test]
    fn adapter_imports_are_recognised() {
        let module = "example.com/app";
        assert!(is_adapter_package("example.com/app/adapter/db", module));
        assert!(is_adapter_package(
            "example.com/app/internal/repository",
            module
        ));
        assert!(is_adapter_package("example.com/app/infra/queue", module));
        assert!(!is_adapter_package("fmt", module));
        assert!(!is_adapter_package(
            "example.com/app/internal/domain",
            module
        ));
    }

    /// The marker must be found in the path below the module root, not in the
    /// module name itself.
    #[test]
    fn module_name_is_not_searched_for_adapter_markers() {
        let module = "github.com/acme/infra-tools";
        assert!(!is_adapter_package(
            "github.com/acme/infra-tools/internal/valueobject",
            module
        ));
        assert!(is_adapter_package(
            "github.com/acme/infra-tools/internal/adapter/postgres",
            module
        ));
    }

    #[test]
    fn mvc_packages_flagged_only_in_hexagonal_projects() {
        let hexagonal = vec![
            "internal/domain".to_string(),
            "internal/controllers".to_string(),
            "internal/models".to_string(),
        ];
        let findings = detect_mvc_in_hexagonal(&hexagonal);
        assert_eq!(findings.len(), 2);
        assert_eq!(findings[0].detector, "mvc_in_hexagonal");

        // No hexagonal markers: an MVC project is not a violation of itself.
        let mvc_only = vec![
            "internal/controllers".to_string(),
            "internal/models".to_string(),
        ];
        assert!(detect_mvc_in_hexagonal(&mvc_only).is_empty());
    }

    /// (case name, package path, source, expected finding lines).
    type CtxCase<'a> = (&'a str, &'a str, &'a str, Vec<u32>);

    /// The package path is part of each case to show it no longer decides
    /// anything: the detector reads scope, not the path.
    fn ctx_background_lines(src: &str) -> Vec<u32> {
        let tree = parse(src);
        detect_context_background(tree.root_node(), src.as_bytes(), "test.go")
            .iter()
            .map(|f| f.line)
            .collect()
    }

    fn assert_ctx_cases(cases: Vec<CtxCase<'_>>) {
        for (name, pkg, src, want) in cases {
            let got = ctx_background_lines(src);
            assert_eq!(got, want, "{name} (package {pkg}):\n{src}");
        }
    }

    /// context.Background() is only a defect where a request context was there
    /// to be used. The detector decided "handler" from the package path, by
    /// substring, so the ADR-012 corpus audit found it reporting `main()` in an
    /// `api/cmd` package (signal.NotifyContext and an OpenTelemetry shutdown,
    /// both correct), a CLI command in an `mcpadapter` package, and any path
    /// containing "rapid" or "capital". None of those had a request in scope, so
    /// no cancellation was dropped and there was nothing to act on (INV-005).
    #[test]
    fn context_background_without_request_in_scope_is_silent() {
        assert_ctx_cases(vec![
            (
                "main in an api package: signal context and telemetry shutdown",
                "api/cmd",
                "package main\n\nimport (\n\t\"context\"\n\t\"os\"\n\t\"os/signal\"\n)\n\nfunc main() {\n\tctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)\n\tdefer stop()\n\totelShutdown := setupTelemetry()\n\tdefer otelShutdown(context.Background())\n\trun(ctx)\n}\n",
                vec![],
            ),
            (
                "CLI command with no request in an adapter package",
                "internal/mcpadapter",
                "package mcpadapter\n\nimport \"context\"\n\nfunc runServe(args []string) error {\n\tctx := context.Background()\n\treturn serve(ctx, args)\n}\n",
                vec![],
            ),
            (
                "package named rapid",
                "internal/rapid",
                "package rapid\n\nimport \"context\"\n\nfunc Run() error {\n\treturn process(context.Background())\n}\n",
                vec![],
            ),
            (
                "package named capital",
                "internal/capital",
                "package capital\n\nimport \"context\"\n\nfunc Recompute() error {\n\treturn rebuild(context.Background())\n}\n",
                vec![],
            ),
            (
                "background workers started from main",
                "api/cmd/worker",
                "package main\n\nimport \"context\"\n\nfunc main() {\n\tgo poll(context.Background())\n\tgo func() {\n\t\tdrain(context.Background())\n\t}()\n\tselect {}\n}\n",
                vec![],
            ),
            (
                "constructor with no context parameter in a handler package",
                "internal/adapter/handler",
                "package handler\n\nimport \"context\"\n\nfunc New() *Handler {\n\treturn &Handler{base: context.Background()}\n}\n",
                vec![],
            ),
            (
                "parameter of another type named like a request",
                "internal/handler",
                "package handler\n\nimport \"context\"\n\nfunc Replay(req Request) error {\n\treturn send(context.Background(), req)\n}\n",
                vec![],
            ),
        ]);
    }

    /// A request context in scope is what makes the risk reachable: the caller
    /// handed this code a cancellation signal and a deadline, and
    /// context.Background() throws both away for the downstream call. That is
    /// true whatever the package is called, so these fire outside handler-named
    /// packages too.
    #[test]
    fn context_background_with_request_in_scope_is_reported() {
        assert_ctx_cases(vec![
            (
                "http handler in a package with no handler-like name",
                "internal/web",
                "package web\n\nimport (\n\t\"context\"\n\t\"net/http\"\n)\n\nfunc Show(w http.ResponseWriter, r *http.Request) {\n\titem, _ := load(context.Background(), r.URL.Path)\n\twrite(w, item)\n}\n",
                vec![9],
            ),
            (
                "method taking ctx calls downstream with context.Background()",
                "internal/service",
                "package service\n\nimport \"context\"\n\nfunc (s *Service) Place(ctx context.Context, id string) error {\n\treturn s.repo.Save(context.Background(), id)\n}\n",
                vec![6],
            ),
            (
                "handler written as a function literal in main",
                "cmd/server",
                "package main\n\nimport (\n\t\"context\"\n\t\"net/http\"\n)\n\nfunc main() {\n\thttp.HandleFunc(\"/\", func(w http.ResponseWriter, r *http.Request) {\n\t\t_ = fetch(context.Background())\n\t})\n}\n",
                vec![10],
            ),
            (
                "function literal nested in a handler",
                "internal/adapter/handler",
                "package handler\n\nimport (\n\t\"context\"\n\t\"net/http\"\n)\n\nfunc Notify(w http.ResponseWriter, r *http.Request) {\n\teach(func(id string) {\n\t\t_ = send(context.Background(), id)\n\t})\n}\n",
                vec![10],
            ),
            (
                "grouped parameters with a context among them",
                "internal/store",
                "package store\n\nimport \"context\"\n\nfunc Load(ctx context.Context, a, b string) error {\n\treturn query(context.Background(), a, b)\n}\n",
                vec![6],
            ),
        ]);
    }

    /// Shapes the ADR-012 corpus produced once scope decided instead of the
    /// package path, each reduced from a real repository (pgx, go-redis, the MCP
    /// Go SDK, grpc-gateway, and two applications). A context is in scope in
    /// every one, and none drops a caller's cancellation for a downstream call:
    /// the Background() value is compared, used as a fallback, given to a
    /// cleanup that must run after cancellation (deferred, or on the error
    /// path, where the caller's context may be why it failed), given to a
    /// goroutine that
    /// outlives the caller, detached on purpose, or handed to a logger.
    #[test]
    fn context_background_that_drops_nothing_is_silent() {
        let wrap = |body: &str| {
            format!(
                "package p\n\nimport \"context\"\n\nfunc (s *S) Do(ctx context.Context) error {{\n{body}\n\treturn nil\n}}\n"
            )
        };
        let bodies = [
            (
                "compared, not passed",
                "\tif ctx != context.Background() {\n\t\ts.watch(ctx)\n\t}",
            ),
            (
                "nil-context fallback",
                "\tif ctx == nil {\n\t\tctx = context.Background()\n\t}",
            ),
            (
                "stored as a default",
                "\tif s.base == nil {\n\t\ts.base = context.Background()\n\t}",
            ),
            (
                "deferred rollback",
                "\ttx := s.begin(ctx)\n\tdefer func() { _ = tx.Rollback(context.Background()) }()",
            ),
            (
                "deferred close",
                "\tconn := s.conn(ctx)\n\tdefer conn.Close(context.Background())",
            ),
            (
                "shutdown after ctx is done",
                "\tgo func() {\n\t\t<-ctx.Done()\n\t\t_ = s.srv.Shutdown(context.Background())\n\t}()",
            ),
            (
                "work handed to a goroutine",
                "\tgo s.audit(context.Background())",
            ),
            (
                "cleanup on the error path",
                "\tif err := s.migrate(ctx); err != nil {\n\t\t_, _ = s.conn.Exec(context.Background(), \"DROP DATABASE scratch\")\n\t\treturn err\n\t}",
            ),
            (
                "detached on purpose",
                "\tlistenCtx, cancel := context.WithCancel(context.Background())\n\ts.listen(listenCtx, cancel)",
            ),
            (
                "detached with a value",
                "\trefresh := context.WithValue(context.Background(), key{}, s.client)\n\ts.refresh(refresh)",
            ),
            (
                "logged",
                "\tinternal.Logger.Printf(context.Background(), \"moving %s\", s.id)",
            ),
            (
                "logged with slog",
                "\ts.log.InfoContext(context.Background(), \"moving\", \"id\", s.id)",
            ),
        ];
        let mut cases: Vec<(String, String)> = bodies
            .iter()
            .map(|(name, body)| (name.to_string(), wrap(body)))
            .collect();
        cases.push((
            "context parameter deliberately ignored".to_string(),
            "package p\n\nimport \"context\"\n\nfunc (s stub) Get(_ context.Context, id string) error {\n\treturn s.real.Get(context.Background(), id)\n}\n".to_string(),
        ));
        for (name, src) in cases {
            assert_eq!(
                ctx_background_lines(&src),
                Vec::<u32>::new(),
                "{name}:\n{src}"
            );
        }
    }

    /// The two existing exemptions still hold inside a request scope: a
    /// deliberately detached context with its own bound, and a call that sets up
    /// a long-lived resource.
    #[test]
    fn context_background_exemptions_hold_in_request_scope() {
        assert_ctx_cases(vec![
            (
                "bounded detached context inside a handler",
                "internal/handler",
                "package handler\n\nimport (\n\t\"context\"\n\t\"net/http\"\n\t\"time\"\n)\n\nfunc Audit(w http.ResponseWriter, r *http.Request) {\n\tctx, cancel := context.WithTimeout(context.Background(), time.Second)\n\tdefer cancel()\n\trecord(ctx)\n}\n",
                vec![],
            ),
            (
                "connection set up from a function that takes ctx",
                "internal/store",
                "package store\n\nimport \"context\"\n\nfunc Open(ctx context.Context, dsn string) (*Pool, error) {\n\treturn pgx.Connect(context.Background(), dsn)\n}\n",
                vec![],
            ),
        ]);
    }
}
