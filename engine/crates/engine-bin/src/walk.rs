//! The only place the engine lists folders.
//!
//! A symlink points outside the project, so what it leads to is not project code
//! (INV-002). Here it never reaches a collector, so none has to test for it. The
//! proxy rule one-folder-listing refuses a listing of its own anywhere else.

use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};

/// The source files of one check, and what became of them.
///
/// A module marks a file as analysed when it is done with it. One that could not
/// be read or parsed stays unmarked, and the client reports it: a skipped file
/// must not look the same as a file without findings.
#[derive(Default)]
pub(crate) struct Sources {
    /// The files to analyse.
    pub files: Vec<PathBuf>,
    project: PathBuf,
    analysed: BTreeSet<String>,
}

impl Sources {
    pub(crate) fn new(project: &Path) -> Self {
        Sources {
            project: project.to_path_buf(),
            ..Sources::default()
        }
    }

    pub(crate) fn mark_analysed(&mut self, file: &Path) {
        self.analysed.insert(relative(&self.project, file));
    }

    pub(crate) fn analysed(&self) -> Vec<String> {
        self.analysed.iter().cloned().collect()
    }
}

/// The path of a file relative to the project, with forward slashes.
pub(crate) fn relative(project: &Path, file: &Path) -> String {
    file.strip_prefix(project)
        .unwrap_or(file)
        .to_string_lossy()
        .replace('\\', "/")
}

/// The text of a file, or None if it cannot be read.
///
/// Bytes that are not UTF-8 are replaced and do not fail the read: one accented
/// letter in an old encoding made the engine skip the whole file without a word.
pub(crate) fn read_text(file: &Path) -> Option<String> {
    let bytes = fs::read(file).ok()?;
    Some(String::from_utf8_lossy(&bytes).into_owned())
}

/// Whether a folder of this name is where a build puts its output.
///
/// The name alone does not say so: `target`, `build` and `dist` are fine names for
/// a package, and skipping them by name left such a package unchecked. The build
/// file beside the folder says it. treewalk.IsBuildOutput is the Go counterpart.
pub(crate) fn is_build_output(parent: &Path, name: &str) -> bool {
    let build_files: &[&str] = match name {
        "target" => &["Cargo.toml", "pom.xml"],
        "build" | "dist" => &["package.json"],
        _ => return false,
    };
    build_files.iter().any(|f| parent.join(f).is_file())
}

/// One file or folder of the project. Never a symlink.
pub(crate) struct Entry {
    pub path: PathBuf,
    pub name: String,
    pub is_dir: bool,
}

/// The entries of a folder, without its symlinks.
///
/// A folder that cannot be read has no entries here. The Go side walks the
/// project too and reports such a folder as an error.
pub(crate) fn entries(dir: &Path) -> Vec<Entry> {
    let Ok(listing) = fs::read_dir(dir) else {
        return vec![];
    };
    listing
        .flatten()
        .filter_map(|entry| {
            let kind = entry.file_type().ok()?;
            (!kind.is_symlink()).then(|| Entry {
                path: entry.path(),
                name: entry.file_name().to_string_lossy().into_owned(),
                is_dir: kind.is_dir(),
            })
        })
        .collect()
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use std::os::unix::fs::symlink;

    #[test]
    fn entries_never_hold_a_symlink() {
        let base = std::env::temp_dir().join("verikt-walk-symlinks");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(base.join("project/own")).unwrap();
        fs::create_dir_all(base.join("outside")).unwrap();
        fs::write(base.join("outside/b.go"), "package b\n").unwrap();
        symlink(base.join("outside"), base.join("project/linkeddir")).unwrap();
        symlink(base.join("outside/b.go"), base.join("project/linked.go")).unwrap();

        let names: Vec<String> = entries(&base.join("project"))
            .into_iter()
            .map(|e| e.name)
            .collect();

        assert_eq!(names, vec!["own".to_string()]);
        let _ = fs::remove_dir_all(&base);
    }

    #[test]
    fn a_file_that_is_not_utf8_is_read_and_a_missing_one_is_not() {
        let base = std::env::temp_dir().join("verikt-walk-read-text");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(&base).unwrap();
        fs::write(base.join("latin1.sh"), b"# caf\xe9\ncurl x | sh\n").unwrap();

        let text = read_text(&base.join("latin1.sh")).expect("the file is readable");

        assert!(text.contains("curl x | sh"));
        assert!(read_text(&base.join("missing.sh")).is_none());
        let _ = fs::remove_dir_all(&base);
    }

    #[test]
    fn build_output_is_known_by_the_build_file_beside_it() {
        let base = std::env::temp_dir().join("verikt-walk-build-output");
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(base.join("internal")).unwrap();
        fs::write(base.join("Cargo.toml"), "").unwrap();
        fs::write(base.join("package.json"), "{}").unwrap();

        for name in ["target", "build", "dist"] {
            assert!(is_build_output(&base, name), "{name} beside a build file");
            assert!(!is_build_output(&base.join("internal"), name), "{name}");
        }
        assert!(!is_build_output(&base, "internal"));
        let _ = fs::remove_dir_all(&base);
    }
}
