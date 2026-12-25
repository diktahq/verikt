use crate::sources::relative;
use std::fs;
use std::path::Path;

/// Every file below a folder, for tests that hand the engine a whole project. The
/// engine itself lists no folder: the client says which files to read.
pub(crate) fn listing(project: &Path) -> Vec<String> {
    fn walk(root: &Path, dir: &Path, out: &mut Vec<String>) {
        for entry in fs::read_dir(dir).unwrap().flatten() {
            if entry.path().is_dir() {
                walk(root, &entry.path(), out);
            } else {
                out.push(relative(root, &entry.path()));
            }
        }
    }
    let mut files = Vec::new();
    walk(project, project, &mut files);
    files.sort();
    files
}
