use crate::pb::ImportAlias;
use crate::sources::Sources;
use crate::syntax::visit;
use regex::Regex;
use std::collections::HashMap;
use std::path::{Component, Path, PathBuf};
use std::sync::LazyLock;
use tree_sitter::Parser;

/// The endings that an import may leave out.
const SOURCE_EXTENSIONS: [&str; 8] = ["ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs"];

/// The files among `target_files` that hold code of a TypeScript project.
pub(crate) fn ts_sources(project: &Path, target_files: &[String]) -> Sources {
    Sources::new(project, target_files, |f| {
        let ending = extension(Path::new(f));
        SOURCE_EXTENSIONS.contains(&ending) || matches!(ending, "vue" | "svelte" | "astro")
    })
}

/// Where one import leads.
#[derive(Debug, PartialEq)]
pub(crate) enum Target {
    /// A path in the project: the file that is meant, or, when no file that is read is,
    /// the path as imported.
    Own(String),
    Package(String),
    /// An alias that nothing in the project explains.
    Unresolved(String),
}

/// Finds out where the imports of a project lead.
pub(crate) struct Resolver<'a> {
    project: &'a Path,
    aliases: &'a [ImportAlias],
    /// The files of the project by how an import names them: `src/db` for `src/db.ts`,
    /// or for `src/db/index.ts` when there is no such file.
    files: HashMap<String, String>,
}

impl<'a> Resolver<'a> {
    pub(crate) fn new(
        project: &'a Path,
        target_files: &[String],
        aliases: &'a [ImportAlias],
    ) -> Self {
        let mut files = HashMap::new();
        for file in target_files {
            files.insert(module_name(Path::new(file)), file.clone());
        }
        for file in target_files {
            if let Some(dir) = module_name(Path::new(file)).strip_suffix("/index") {
                files.entry(dir.to_string()).or_insert_with(|| file.clone());
            }
        }
        Resolver {
            project,
            aliases,
            files,
        }
    }

    pub(crate) fn resolve(&self, file: &Path, specifier: &str) -> Target {
        let dir = file.parent().unwrap_or(self.project);
        if specifier.starts_with('.') {
            let target = normalize_path(&dir.join(specifier));
            return match target.strip_prefix(self.project) {
                Ok(own) => {
                    let module = module_name(own);
                    Target::Own(self.files.get(&module).cloned().unwrap_or(module))
                }
                Err(_) => Target::Package(specifier.to_string()),
            };
        }
        let dir = crate::sources::relative(self.project, dir);
        if let Some(targets) = self.alias_targets(&dir, specifier) {
            let known = targets.iter().find_map(|t| self.files.get(t));
            return match known.or(targets.first()) {
                Some(target) => Target::Own(target.clone()),
                None => Target::Unresolved(specifier.to_string()),
            };
        }
        // No package can have such a name, so it is an alias from a file that verikt does
        // not read, such as the config of a bundler.
        if specifier.starts_with("@/") || specifier.starts_with("~/") {
            return Target::Unresolved(specifier.to_string());
        }
        Target::Package(specifier.to_string())
    }

    /// The modules that the closest matching alias names. An alias of a nearer folder
    /// wins over one further up, and a longer one over a shorter one, as in tsc.
    fn alias_targets(&self, dir: &str, specifier: &str) -> Option<Vec<String>> {
        let (alias, star) = self
            .aliases
            .iter()
            .filter(|a| holds(&a.dir, dir))
            .filter_map(|a| Some((a, match_star(&a.pattern, specifier)?)))
            .max_by_key(|(a, _)| {
                let exact = !a.pattern.contains('*');
                (exact, a.dir.len(), a.pattern.len())
            })?;
        let targets = alias.targets.iter();
        Some(
            targets
                .map(|t| module_name(&normalize_path(Path::new(&t.replacen('*', star, 1)))))
                .collect(),
        )
    }
}

/// Whether `dir` is the folder `outer` or lies in it. "." and "" are the project.
fn holds(outer: &str, dir: &str) -> bool {
    matches!(outer, "." | "")
        || dir
            .strip_prefix(outer)
            .is_some_and(|rest| rest.is_empty() || rest.starts_with('/'))
}

/// The text that the "*" of the pattern stands for, "" without one, or None when the
/// pattern does not match.
fn match_star<'s>(pattern: &str, specifier: &'s str) -> Option<&'s str> {
    match pattern.split_once('*') {
        Some((before, after)) => specifier.strip_prefix(before)?.strip_suffix(after),
        None => (pattern == specifier).then_some(""),
    }
}

/// The path of a module as an import names it: without the ending of a source file.
fn module_name(path: &Path) -> String {
    let named = if SOURCE_EXTENSIONS.contains(&extension(path)) {
        path.with_extension("")
    } else {
        path.to_path_buf()
    };
    named.to_string_lossy().replace('\\', "/")
}

/// The imports of a TypeScript, JavaScript, Vue, Svelte or Astro file, as written.
pub(crate) fn ts_imports(file: &Path, source: &str) -> Vec<String> {
    let mut specifiers = Vec::new();
    for script in scripts(file, source) {
        let mut parser = Parser::new();
        let language = if script.casts {
            tree_sitter_typescript::LANGUAGE_TYPESCRIPT.into()
        } else {
            tree_sitter_typescript::LANGUAGE_TSX.into()
        };
        parser
            .set_language(&language)
            .expect("tree-sitter-typescript language load failed");
        if let Some(tree) = parser.parse(script.source, None) {
            collect_import_specifiers(tree.root_node(), script.source, &mut specifiers);
        }
    }
    specifiers
}

struct Script<'s> {
    source: &'s str,
    /// `<T>x` is a cast in TypeScript and the start of an element where JSX is allowed,
    /// which is in every JavaScript file.
    casts: bool,
}

/// The parts of a file that are code: all of it, or the scripts of a component.
fn scripts<'s>(file: &Path, source: &'s str) -> Vec<Script<'s>> {
    static SCRIPT: LazyLock<Regex> = LazyLock::new(|| {
        Regex::new(r#"(?is)<script\b((?:[^>"']|"[^"]*"|'[^']*')*)>(.*?)</script\s*>"#)
            .expect("the pattern compiles")
    });
    static FRONTMATTER: LazyLock<Regex> = LazyLock::new(|| {
        Regex::new(r"(?s)\A\s*---[^\n]*\n(.*?)\n---").expect("the pattern compiles")
    });
    let ending = extension(file);
    if !matches!(ending, "vue" | "svelte" | "astro") {
        let casts = matches!(ending, "ts" | "mts" | "cts");
        return vec![Script { source, casts }];
    }
    let mut found = Vec::new();
    if ending == "astro"
        && let Some(front) = FRONTMATTER.captures(source).and_then(|c| c.get(1))
    {
        found.push(Script {
            source: front.as_str(),
            casts: true,
        });
    }
    for script in SCRIPT.captures_iter(source) {
        if let (Some(attributes), Some(code)) = (script.get(1), script.get(2)) {
            let attributes = attributes.as_str();
            found.push(Script {
                source: code.as_str(),
                casts: attributes.contains("ts") && !attributes.contains("tsx"),
            });
        }
    }
    found
}

/// Collects the strings that name what a file imports.
fn collect_import_specifiers(root: tree_sitter::Node, source: &str, out: &mut Vec<String>) {
    visit(root, |node| {
        let mut children = node.walk();
        match node.kind() {
            // import X from '...' | import '...' | import X = require('...')
            "import_statement" | "import_require_clause" => {
                if let Some(name) = node
                    .children(&mut children)
                    .find(|child| child.kind() == "string")
                {
                    push_string_value(name, source, out);
                    return false;
                }
            }
            // export X from '...', and not export default '...'
            "export_statement" => {
                if let Some(name) = node.child_by_field_name("source") {
                    push_string_value(name, source, out);
                    return false;
                }
            }
            // require('...') | import('...'), the second also as a type
            "call_expression" => {
                if let Some(function) = node.child_by_field_name("function")
                    && matches!(
                        &source[function.byte_range()],
                        "require" | "import" | "require.resolve"
                    )
                    && let Some(arguments) = node.child_by_field_name("arguments")
                    && let Some(name) = arguments
                        .children(&mut children)
                        .find(|arg| arg.kind() == "string" || is_plain_template(*arg))
                {
                    push_string_value(name, source, out);
                }
            }
            _ => {}
        }
        true
    });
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

#[cfg(test)]
mod tests {
    use super::*;

    fn no_root() -> PathBuf {
        PathBuf::from("/project")
    }

    fn parse(file: &str, src: &str) -> Vec<String> {
        let root = no_root();
        let path = root.join(file);
        let resolver = Resolver::new(&root, &[], &[]);
        let mut imports: Vec<String> = ts_imports(&path, src)
            .iter()
            .map(|import| match resolver.resolve(&path, import) {
                Target::Own(target) | Target::Package(target) | Target::Unresolved(target) => {
                    target
                }
            })
            .collect();
        imports.sort();
        imports
    }

    fn alias(dir: &str, pattern: &str, targets: &[&str]) -> ImportAlias {
        ImportAlias {
            dir: dir.to_string(),
            pattern: pattern.to_string(),
            targets: targets.iter().map(|t| t.to_string()).collect(),
        }
    }

    #[test]
    fn an_alias_leads_to_a_module_of_the_project() {
        let files = [
            "src/adapters/db.ts",
            "src/lib/index.ts",
            "pkg/api/src/index.ts",
        ];
        let files: Vec<String> = files.iter().map(|f| f.to_string()).collect();
        let aliases = [
            alias(".", "@/*", &["generated/*", "src/*"]),
            alias(".", "@/lib", &["src/lib/index.ts"]),
            alias("pkg/api", "@/*", &["pkg/api/src/*"]),
            alias(
                ".",
                "@acme/api",
                &["pkg/api/dist/index.js", "pkg/api/src/index"],
            ),
        ];
        let root = no_root();
        let resolver = Resolver::new(&root, &files, &aliases);
        let from = |file: &str, import: &str| resolver.resolve(&root.join(file), import);

        let own = |path: &str| Target::Own(path.to_string());
        assert_eq!(from("src/a.ts", "@/adapters/db"), own("src/adapters/db.ts"));
        assert_eq!(from("src/a.ts", "@/lib"), own("src/lib/index.ts"));
        assert_eq!(from("src/a.ts", "@acme/api"), own("pkg/api/src/index.ts"));
        assert_eq!(from("pkg/api/a.ts", "@/index"), own("pkg/api/src/index.ts"));
        assert_eq!(from("src/a.ts", "./lib"), own("src/lib/index.ts"));
        assert_eq!(
            from("src/a.ts", "./adapters/db.js"),
            own("src/adapters/db.ts")
        );
        assert_eq!(from("src/a.ts", "./missing.js"), own("src/missing"));
        assert_eq!(from("src/a.ts", "zod"), Target::Package("zod".into()));
        assert_eq!(from("src/a.ts", "~/b"), Target::Unresolved("~/b".into()));
    }

    #[test]
    fn the_scripts_of_a_component_are_read() {
        let vue = "<template><p>import x from './no'</p></template>\n<script setup lang=\"ts\" generic=\"T extends A<B>\">\nimport { save } from '../adapters/db'\nconst t = <T>x\n</script>\n";
        assert_eq!(parse("src/domain/a.vue", vue), vec!["src/adapters/db"]);
        let svelte = "<script>\nimport { save } from '../adapters/db'\n</script>\n<p>{save}</p>\n";
        assert_eq!(
            parse("src/domain/a.svelte", svelte),
            vec!["src/adapters/db"]
        );
        let astro = "---\nimport { save } from '../adapters/db'\n---\n<p />\n<script>import '../b'</script>\n";
        assert_eq!(
            parse("src/domain/a.astro", astro),
            vec!["src/adapters/db", "src/b"]
        );
    }

    /// One bundled file ended the engine, and with it the check of every other file.
    #[test]
    fn a_deep_expression_is_read() {
        let sum = vec!["\"a\""; 60_000].join("+");
        let source = format!("import {{ b }} from '../b/b';\nvar s = {sum};\n");
        assert_eq!(parse("src/a/x.js", &source), vec!["src/b/b"]);
    }

    #[test]
    fn an_exported_string_is_no_import() {
        assert!(parse("src/a/x.ts", "export default '../b/b';").is_empty());
        assert_eq!(
            parse("src/a/x.ts", "export * from '../b/b';"),
            vec!["src/b/b"]
        );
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
}
