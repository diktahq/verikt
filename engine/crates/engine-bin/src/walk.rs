//! The only place the engine lists folders.
//!
//! A symlink points outside the project, so what it leads to is not project code
//! (INV-002). Here it never reaches a collector, so none has to test for it. The
//! proxy rule one-folder-listing refuses a listing of its own anywhere else.

use std::fs;
use std::path::{Path, PathBuf};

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
}
