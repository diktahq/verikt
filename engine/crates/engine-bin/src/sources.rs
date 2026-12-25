//! The files of one check, and what became of them.
//!
//! The client names them (internal/project). The engine lists no folder: it used to
//! walk the project with skip rules of its own, and a file that only one side left
//! out passed the check.

use std::collections::BTreeSet;
use std::fs;
use std::io::Read;
use std::path::{Path, PathBuf};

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
    /// The files among `target_files` that `wanted` holds for.
    ///
    /// A path that leads elsewhere, by a symlink or by `..`, is left out: verikt
    /// reads nothing outside the project (INV-002).
    pub(crate) fn new(
        project: &Path,
        target_files: &[String],
        wanted: impl Fn(&str) -> bool,
    ) -> Self {
        let files = target_files
            .iter()
            .filter(|f| wanted(f))
            .map(|f| project.join(f))
            .filter(|f| f.canonicalize().is_ok_and(|real| real == *f))
            .collect();
        Sources {
            files,
            project: project.to_path_buf(),
            analysed: BTreeSet::new(),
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

/// What a file holds. The Go counterpart is rules.readText, and a test holds the two
/// to each other.
#[derive(Debug, PartialEq)]
pub(crate) enum Content {
    Text(String),
    Binary,
    Unreadable,
}

/// How much of a file says whether it is binary.
const HEAD: u64 = 8000;

/// Reads a file as text.
///
/// Text in an old encoding is read with its odd bytes replaced: one accented letter
/// made the engine skip the whole file without a word. UTF-16 is read by its byte
/// order mark. A zero byte alone does not make a file binary: it hid the rest of a
/// shell script from every rule.
pub(crate) fn read(file: &Path) -> Content {
    let Ok(mut handle) = fs::File::open(file) else {
        return Content::Unreadable;
    };
    let mut bytes = Vec::new();
    if handle.by_ref().take(HEAD).read_to_end(&mut bytes).is_err() {
        return Content::Unreadable;
    }
    if is_binary(&bytes) {
        return Content::Binary;
    }
    if handle.read_to_end(&mut bytes).is_err() {
        return Content::Unreadable;
    }
    Content::Text(decode(&bytes))
}

/// The code in a file, or None if it cannot be read. A parser takes a zero byte for
/// the end of the file, so it becomes a space.
pub(crate) fn read_code(file: &Path) -> Option<String> {
    let bytes = fs::read(file).ok()?;
    Some(decode(&bytes).replace('\0', " "))
}

fn decode(bytes: &[u8]) -> String {
    let utf16 = |unit: fn([u8; 2]) -> u16| {
        let units: Vec<u16> = bytes[2..]
            .chunks_exact(2)
            .map(|pair| unit([pair[0], pair[1]]))
            .collect();
        String::from_utf16_lossy(&units)
    };
    match bytes {
        [0xff, 0xfe, ..] => utf16(u16::from_le_bytes),
        [0xfe, 0xff, ..] => utf16(u16::from_be_bytes),
        [0xef, 0xbb, 0xbf, text @ ..] => String::from_utf8_lossy(text).into_owned(),
        _ => String::from_utf8_lossy(bytes).into_owned(),
    }
}

/// Whether the start of a file is that of a binary one: it is no UTF-8 and holds
/// control characters that no text has. A script is always text.
fn is_binary(head: &[u8]) -> bool {
    if head.starts_with(b"%PDF-") {
        return true;
    }
    if [&b"#!"[..], b"\xff\xfe", b"\xfe\xff"]
        .iter()
        .any(|text| head.starts_with(text))
    {
        return false;
    }
    let cut_short = |e: std::str::Utf8Error| e.error_len().is_none();
    let is_utf8 = std::str::from_utf8(head).map_or_else(cut_short, |_| true);
    !is_utf8 && head.iter().any(|b| matches!(b, 0..=8 | 14..=26 | 28..=31))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture(name: &str) -> PathBuf {
        let base = std::env::temp_dir().join(name);
        let _ = fs::remove_dir_all(&base);
        fs::create_dir_all(base.join("project")).unwrap();
        base.canonicalize().unwrap()
    }

    #[test]
    #[cfg(unix)]
    fn a_path_that_leaves_the_project_is_left_out() {
        use std::os::unix::fs::symlink;
        let base = fixture("verikt-sources-outside");
        let project = base.join("project");
        fs::create_dir_all(base.join("outside")).unwrap();
        fs::write(project.join("own.go"), "package a\n").unwrap();
        fs::write(base.join("outside/b.go"), "package b\n").unwrap();
        symlink(base.join("outside"), project.join("folder")).unwrap();
        symlink(base.join("outside/b.go"), project.join("file.go")).unwrap();

        let named: Vec<String> = ["own.go", "folder/b.go", "file.go", "../outside/b.go"]
            .map(String::from)
            .to_vec();
        let sources = Sources::new(&project, &named, |_| true);

        assert_eq!(sources.files, vec![project.join("own.go")]);
        let _ = fs::remove_dir_all(&base);
    }

    /// The cases of internal/rules/testdata/encodings.txt: a name, whether the file is
    /// text, and its bytes. Go reads the same file.
    #[test]
    fn text_is_told_from_binary_as_the_go_side_does() {
        let cases = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../../internal/rules/testdata/encodings.txt");
        let project = fixture("verikt-sources-encodings").join("project");
        let mut checked = 0;
        for line in fs::read_to_string(cases).unwrap().lines() {
            if line.starts_with('#') {
                continue;
            }
            let (name, rest) = line.split_once(": ").unwrap();
            let (want, hex) = rest.split_once(' ').unwrap();
            let bytes: Vec<u8> = hex
                .split(' ')
                .map(|h| u8::from_str_radix(h, 16).unwrap())
                .collect();
            let file = project.join("case");
            fs::write(&file, bytes).unwrap();

            match (want, read(&file)) {
                ("text", Content::Text(text)) => assert!(text.contains("curl"), "{name}: {text:?}"),
                ("binary", got) => assert_eq!(got, Content::Binary, "{name}"),
                (_, got) => panic!("{name}: want {want}, got {got:?}"),
            }
            checked += 1;
        }
        assert!(checked >= 9, "read only {checked} cases");
        assert_eq!(read(&project.join("missing")), Content::Unreadable);
    }
}
