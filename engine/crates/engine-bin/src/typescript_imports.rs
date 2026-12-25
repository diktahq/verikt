use crate::walk::{Sources, entries, is_build_output};
use std::path::{Component, Path, PathBuf};
use tree_sitter::Parser;

/// The files that hold the code of a TypeScript project. A `.js` file imports as
/// well as a `.ts` one does, and leaving it out let a forbidden import pass. Go
/// has the same list in sourceExtensions, and a test compares the two.
const SOURCE_EXTENSIONS: [&str; 8] = ["ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs"];

/// Extract the module import specifiers from TypeScript or JavaScript source.
///
/// Relative imports (`./foo`, `../bar`) are resolved against `file_path`'s
/// directory and returned as paths relative to `project_root`.
/// Non-relative imports (npm packages, path aliases) are returned as-is.
pub fn extract_ts_imports(file_path: &Path, source: &str, project_root: &Path) -> Vec<String> {
    // `<T>x` is a cast in TypeScript and the start of an element where JSX is
    // allowed, which is in every JavaScript file.
    let casts = matches!(extension(file_path), "ts" | "mts" | "cts");

    let mut parser = Parser::new();
    let lang = if casts {
        tree_sitter_typescript::LANGUAGE_TYPESCRIPT.into()
    } else {
        tree_sitter_typescript::LANGUAGE_TSX.into()
    };
    parser
        .set_language(&lang)
        .expect("tree-sitter-typescript language load failed");

    let tree = match parser.parse(source, None) {
        Some(t) => t,
        None => return vec![],
    };

    let mut specifiers = Vec::new();
    collect_import_specifiers(tree.root_node(), source, &mut specifiers);

    let file_dir = file_path.parent().unwrap_or(Path::new(""));
    specifiers
        .into_iter()
        .map(|s| resolve_specifier(&s, file_dir, project_root))
        .collect()
}

/// Recursively collect import/require source strings from the AST.
fn collect_import_specifiers(node: tree_sitter::Node, source: &str, out: &mut Vec<String>) {
    match node.kind() {
        // import X from '...' | import '...' | export X from '...'
        // import X = require('...')
        "import_statement" | "export_statement" | "import_require_clause" => {
            for i in 0..node.child_count() {
                if let Some(child) = node.child(i)
                    && child.kind() == "string"
                {
                    push_string_value(child, source, out);
                    return;
                }
            }
        }
        // require('...') | import('...'), the second also as a type
        "call_expression" => {
            if let Some(fn_node) = node.child_by_field_name("function")
                && matches!(&source[fn_node.byte_range()], "require" | "import")
                && let Some(args) = node.child_by_field_name("arguments")
            {
                for i in 0..args.child_count() {
                    let Some(arg) = args.child(i) else { continue };
                    if arg.kind() == "string" || is_plain_template(arg) {
                        push_string_value(arg, source, out);
                        break;
                    }
                }
            }
        }
        _ => {}
    }
    for i in 0..node.child_count() {
        if let Some(child) = node.child(i) {
            collect_import_specifiers(child, source, out);
        }
    }
}

/// True for a template string that holds no `${}`, so its value is known.
fn is_plain_template(node: tree_sitter::Node) -> bool {
    node.kind() == "template_string"
        && !(0..node.child_count())
            .filter_map(|i| node.child(i))
            .any(|c| c.kind() == "template_substitution")
}

fn push_string_value(node: tree_sitter::Node, source: &str, out: &mut Vec<String>) {
    let raw = &source[node.byte_range()];
    // Strip surrounding quotes (single, double, or template literal).
    let inner = raw.trim_matches('"').trim_matches('\'').trim_matches('`');
    if !inner.is_empty() {
        out.push(inner.to_string());
    }
}

/// Resolve a TypeScript import specifier to a normalised path.
/// Relative specifiers are resolved against `file_dir` and made relative to
/// `project_root`. Non-relative specifiers are returned unchanged.
fn resolve_specifier(specifier: &str, file_dir: &Path, project_root: &Path) -> String {
    if !specifier.starts_with('.') {
        return specifier.to_string();
    }

    let resolved = normalize_path(&file_dir.join(specifier));
    let without_ext = strip_ts_extension(&resolved);

    without_ext
        .strip_prefix(project_root)
        .map(|p| p.to_string_lossy().replace('\\', "/"))
        .unwrap_or_else(|_| without_ext.to_string_lossy().replace('\\', "/"))
}

fn strip_ts_extension(path: &Path) -> PathBuf {
    if SOURCE_EXTENSIONS.contains(&extension(path)) {
        path.with_extension("")
    } else {
        path.to_path_buf()
    }
}

fn extension(path: &Path) -> &str {
    path.extension().and_then(|e| e.to_str()).unwrap_or("")
}

fn normalize_path(path: &Path) -> PathBuf {
    let mut parts: Vec<Component> = Vec::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::ParentDir => match parts.last() {
                Some(Component::Normal(_)) => {
                    parts.pop();
                }
                _ => parts.push(component),
            },
            other => parts.push(other),
        }
    }
    parts.iter().collect()
}

/// Return true if a resolved TypeScript import is project-internal.
/// Relative imports are resolved to project-relative paths (e.g. `src/domain/index`).
/// NPM packages are either bare names (`express`) or scoped (`@prisma/client`).
/// A path is internal when it contains a `/` and is not a scoped npm package.
pub fn is_internal_ts_import(to_pkg: &str) -> bool {
    to_pkg.contains('/') && !to_pkg.starts_with('@')
}

/// Walk all source files under the project, respecting target_files filter.
/// Skips `node_modules`, build output and hidden directories.
///
/// Test files are excluded, as they are for Go (INV-004). A test legitimately
/// reaches across layers to assemble a fixture, so counting its imports produced
/// dependency violations for code that is not part of the architecture — the same
/// 14-findings failure INV-004 was written about, which was only ever fixed on
/// the Go side.
pub(crate) fn collect_ts_files(project: &Path, target_files: &[String]) -> Sources {
    let mut sources = Sources::new(project);
    let mut candidates = Vec::new();
    if !target_files.is_empty() {
        // Both entry points must apply the same exclusions: `--staged` passes an
        // explicit list, and this branch applied none of them.
        candidates = target_files
            .iter()
            .filter(|f| is_ts_source(f) && !is_ts_test_path(f) && !is_in_testdata(f))
            .map(|f| project.join(f))
            .collect();
    } else {
        collect_ts_files_recursive(project, &mut candidates);
    }
    for file in candidates {
        if is_compiled(&file) {
            sources.mark_analysed(&file);
        } else {
            sources.files.push(file);
        }
    }
    sources
}

/// True if the path names a file that holds code of a TypeScript project.
fn is_ts_source(path: &str) -> bool {
    SOURCE_EXTENSIONS.contains(&extension(Path::new(path)))
}

/// True for a JavaScript file that the compiler wrote: its source lies beside it.
///
/// `./x.js` means the source x.ts to TypeScript as well, so the two cannot be
/// different modules.
fn is_compiled(file: &Path) -> bool {
    let sources: &[&str] = match extension(file) {
        "js" => &["ts", "tsx"],
        "jsx" => &["tsx"],
        "mjs" => &["mts"],
        "cjs" => &["cts"],
        _ => return false,
    };
    sources.iter().any(|e| file.with_extension(e).is_file())
}

/// True if the path is a TypeScript test file, by either of the two conventions:
/// a `.test.`/`.spec.` infix, or a `__tests__` directory.
fn is_ts_test_path(path: &str) -> bool {
    let normalized = path.replace('\\', "/");
    if normalized
        .split('/')
        .any(|segment| segment == "__tests__" || segment == "__mocks__")
    {
        return true;
    }
    let name = normalized.rsplit('/').next().unwrap_or(&normalized);
    let stem = Path::new(name).file_stem().and_then(|s| s.to_str());
    is_ts_source(name) && stem.is_some_and(|s| s.ends_with(".test") || s.ends_with(".spec"))
}

/// True if a project-relative path lies under a `testdata` directory.
fn is_in_testdata(path: &str) -> bool {
    path.replace('\\', "/")
        .split('/')
        .any(|segment| segment == "testdata")
}

fn collect_ts_files_recursive(dir: &Path, files: &mut Vec<PathBuf>) {
    for entry in entries(dir) {
        let name = entry.name.as_str();
        if entry.is_dir {
            if matches!(
                name,
                "node_modules" | "testdata" | "__tests__" | "__mocks__"
            ) || name.starts_with('.')
                || is_build_output(dir, name)
            {
                continue;
            }
            collect_ts_files_recursive(&entry.path, files);
        } else if is_ts_source(name) && !is_ts_test_path(name) {
            files.push(entry.path);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn no_root() -> PathBuf {
        PathBuf::from("/project")
    }

    fn parse(file: &str, src: &str) -> Vec<String> {
        let root = no_root();
        let path = root.join(file);
        let mut imports = extract_ts_imports(&path, src, &root);
        imports.sort();
        imports
    }

    /// A symlinked directory is not project-local code (INV-002), and following
    /// one can escape the project or loop forever on a cycle.
    #[test]
    #[cfg(unix)]
    fn collect_ts_files_skips_symlinked_dirs() {
        use std::os::unix::fs::symlink;

        let base = std::env::temp_dir().join("verikt-ts-symlink-test");
        let project = base.join("project");
        let outside = base.join("outside");
        let _ = std::fs::remove_dir_all(&base);
        std::fs::create_dir_all(project.join("src")).unwrap();
        std::fs::create_dir_all(&outside).unwrap();

        std::fs::write(project.join("src").join("real.ts"), "export const a = 1;\n").unwrap();
        std::fs::write(outside.join("external.ts"), "export const b = 2;\n").unwrap();
        symlink(&outside, project.join("linked")).unwrap();

        let files = collect_ts_files(&project, &[]).files;

        let names: Vec<String> = files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();
        assert!(names.contains(&"real.ts".to_string()), "got {names:?}");
        assert!(
            !names.contains(&"external.ts".to_string()),
            "symlinked directory was followed: {names:?}"
        );

        let _ = std::fs::remove_dir_all(&base);
    }

    /// INV-004 applies to every language the engine parses, and TypeScript never
    /// got the fix. A test importing across layers to build a fixture was read as
    /// a dependency violation: `src/domain/user.test.ts` importing
    /// `../infrastructure/db` failed the check.
    #[test]
    fn collect_ts_files_skips_test_files() {
        let base = std::env::temp_dir().join("verikt-ts-testfiles");
        let project = base.join("project");
        let _ = std::fs::remove_dir_all(&base);
        std::fs::create_dir_all(project.join("src").join("domain")).unwrap();
        std::fs::create_dir_all(project.join("src").join("__tests__")).unwrap();

        let domain = project.join("src").join("domain");
        for name in [
            "user.ts",
            "user.test.ts",
            "user.spec.ts",
            "widget.test.tsx",
            "widget.spec.tsx",
        ] {
            std::fs::write(domain.join(name), "export const a = 1;\n").unwrap();
        }
        std::fs::write(
            project.join("src").join("__tests__").join("helpers.ts"),
            "export const h = 1;\n",
        )
        .unwrap();

        let names: Vec<String> = collect_ts_files(&project, &[])
            .files
            .iter()
            .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
            .collect();

        assert_eq!(
            names,
            vec!["user.ts".to_string()],
            "only non-test sources are analysed, got {names:?}"
        );

        let _ = std::fs::remove_dir_all(&base);
    }

    /// `--staged` supplies an explicit file list, and that branch applied none of
    /// the exclusions the recursive walk applies.
    #[test]
    fn collect_ts_files_applies_exclusions_to_explicit_targets() {
        let project = std::env::temp_dir().join("verikt-ts-explicit");
        let names: Vec<String> = collect_ts_files(
            &project,
            &[
                "src/domain/user.ts".to_string(),
                "src/domain/user.test.ts".to_string(),
                "src/domain/user.spec.tsx".to_string(),
                "src/__tests__/helpers.ts".to_string(),
                "testdata/fixture/bad.ts".to_string(),
                "README.md".to_string(),
            ],
        )
        .files
        .iter()
        .map(|f| f.file_name().unwrap().to_string_lossy().to_string())
        .collect();

        assert_eq!(names, vec!["user.ts".to_string()], "got {names:?}");
    }

    #[test]
    fn default_import() {
        let imports = parse(
            "src/transport/http/server.ts",
            "import express from 'express';\n",
        );
        assert_eq!(imports, vec!["express"]);
    }

    #[test]
    fn named_import() {
        let imports = parse(
            "src/transport/http/server.ts",
            "import { Router } from 'express';\n",
        );
        assert_eq!(imports, vec!["express"]);
    }

    #[test]
    fn relative_import_resolved() {
        let imports = parse(
            "src/transport/http/server.ts",
            "import { Logger } from '../../infrastructure/logger';\n",
        );
        assert_eq!(imports, vec!["src/infrastructure/logger"]);
    }

    #[test]
    fn side_effect_import() {
        let imports = parse("src/index.ts", "import 'reflect-metadata';\n");
        assert_eq!(imports, vec!["reflect-metadata"]);
    }

    #[test]
    fn reexport_from() {
        let imports = parse("src/domain/index.ts", "export { User } from './user';\n");
        assert_eq!(imports, vec!["src/domain/user"]);
    }

    #[test]
    fn require_call() {
        let imports = parse("src/index.ts", "const fs = require('fs');\n");
        assert_eq!(imports, vec!["fs"]);
    }

    #[test]
    fn scoped_package_not_internal() {
        assert!(!is_internal_ts_import("@prisma/client"));
        assert!(!is_internal_ts_import("@types/node"));
    }

    #[test]
    fn project_relative_path_is_internal() {
        assert!(is_internal_ts_import("src/domain/user"));
        assert!(is_internal_ts_import("src/infrastructure/db"));
    }

    #[test]
    fn bare_package_not_internal() {
        assert!(!is_internal_ts_import("express"));
        assert!(!is_internal_ts_import("pino"));
    }

    #[test]
    fn tsx_file_parsed() {
        let imports = parse(
            "src/components/Button.tsx",
            "import React from 'react';\nimport { theme } from '../theme';\n",
        );
        assert_eq!(imports, vec!["react", "src/theme"]);
    }

    /// Every way to import another file counts. Only the first two did.
    #[test]
    fn every_form_of_import_is_seen() {
        for source in [
            "import { b } from '../b/b';",
            "const b = require('../b/b');",
            "const b = await import('../b/b');",
            "import b = require('../b/b');",
            "type B = import('../b/b').B;",
            "const b = require(`../b/b`);",
        ] {
            assert_eq!(parse("src/a/x.ts", source), vec!["src/b/b"], "{source}");
        }
        assert!(parse("src/a/x.ts", "const b = require(`../b/${name}`);").is_empty());
    }

    /// JSX in a `.js` file must not hide the import above it.
    #[test]
    fn jsx_is_read_in_javascript_files() {
        let source = "import { b } from '../b/b';\nexport const x = () => <p>{b}</p>;\nconst c = require('../c/c');\n";
        for file in ["src/a/x.js", "src/a/x.jsx", "src/a/x.mjs", "src/a/x.tsx"] {
            assert_eq!(parse(file, source), vec!["src/b/b", "src/c/c"], "{file}");
        }
    }

    /// `tsc` without an outDir writes x.js beside x.ts. That is output, and a stale
    /// one would report an import that the source no longer has. It is named as
    /// analysed, because it is left out on purpose.
    #[test]
    fn a_js_file_is_source_unless_its_ts_source_lies_beside_it() {
        let project = std::env::temp_dir().join("verikt-ts-compiled");
        let _ = std::fs::remove_dir_all(&project);
        std::fs::create_dir_all(project.join("src")).unwrap();
        for file in ["out.ts", "out.js", "own.js", "own.test.js", "types.d.ts"] {
            std::fs::write(project.join("src").join(file), "").unwrap();
        }

        let sources = collect_ts_files(&project, &[]);
        let mut names: Vec<String> = sources
            .files
            .iter()
            .map(|f| crate::walk::relative(&project, f))
            .collect();
        names.sort();

        assert_eq!(names, vec!["src/out.ts", "src/own.js", "src/types.d.ts"]);
        assert_eq!(sources.analysed(), vec!["src/out.js"]);
        let _ = std::fs::remove_dir_all(&project);
    }
}
