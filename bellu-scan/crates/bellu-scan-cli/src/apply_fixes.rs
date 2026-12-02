//! `--apply-fixes` (task 21.51, Requirements 21.6 to 21.8): writes the
//! replacements that code Findings suggest.
//!
//! The only files written are regular files below the scan target. A path is
//! refused when the target-relative path has a symbolic link on any component
//! or the file is not a regular file; a file is skipped when its content is
//! no longer the content the Finding was made from (SHA-256 of the scan-time
//! bytes), or when it is not UTF-8. Each file is replaced as a whole: the
//! new content goes to a temporary file in the same directory (permissions
//! copied from the original), is flushed, and is renamed over the original,
//! so a reader sees the old or the new file and never a partial one. When two
//! replacements of a file overlap, neither is applied and a warning names the
//! file and both rule IDs.
use bellu_scan_finding::{
    Details, Finding, FixEdit, FixSuggestion, Warning, apply_edits, content_digest,
};
use std::collections::BTreeMap;
use std::fs;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
/// What `--apply-fixes` did.
#[derive(Debug, Default)]
pub struct Applied {
    /// Target-relative paths of the files that were rewritten, with the
    /// number of replacements applied to each.
    pub modified: Vec<(String, usize)>,
    /// Overlaps and skipped files, for the Report.
    pub warnings: Vec<Warning>,
}
impl Applied {
    /// The text printed after the normal output.
    pub fn render(&self) -> String {
        let edits: usize = self.modified.iter().map(|(_, n)| n).sum();
        let mut out = format!(
            "Applied {edits} fix(es) in {} file(s).\n",
            self.modified.len()
        );
        for (path, n) in &self.modified {
            out.push_str(&format!("  modified {path} ({n})\n"));
        }
        out
    }
}
/// Applies the fixes of `findings` below `root`.
pub fn apply(root: &Path, findings: &[Finding]) -> Applied {
    let mut by_file: BTreeMap<&str, Vec<(&str, &FixSuggestion)>> = BTreeMap::new();
    for f in findings {
        if let Details::Code(c) = f.details()
            && let Some(fix) = &c.fix
        {
            by_file
                .entry(f.file().as_str())
                .or_default()
                .push((f.rule_id(), fix));
        }
    }
    let mut out = Applied::default();
    for (rel, fixes) in by_file {
        match apply_file(root, rel, &fixes, &mut out.warnings) {
            Ok(0) => {}
            Ok(n) => out.modified.push((rel.to_owned(), n)),
            Err(why) => out.warnings.push(skipped(rel, &why)),
        }
    }
    out
}
fn skipped(rel: &str, why: &str) -> Warning {
    let w = Warning::new("fix_skipped", format!("{rel}: fixes not applied: {why}"));
    match bellu_scan_finding::RelPath::parse(rel) {
        Ok(p) => w.with_file(p),
        Err(_) => w,
    }
}
/// Returns the number of replacements written to the file.
fn apply_file(
    root: &Path,
    rel: &str,
    fixes: &[(&str, &FixSuggestion)],
    warnings: &mut Vec<Warning>,
) -> Result<usize, String> {
    let path = checked_path(root, rel)?;
    let bytes = read_regular(&path)?;
    let digest = content_digest(&bytes);
    if fixes.iter().any(|(_, f)| f.source_sha256 != digest) {
        return Err("the file changed since it was scanned".to_owned());
    }
    let text = String::from_utf8(bytes).map_err(|_| "the file is not UTF-8 text".to_owned())?;
    let edits: Vec<FixEdit<'_>> = fixes
        .iter()
        .map(|(rule, f)| FixEdit {
            rule_id: rule,
            start: usize::try_from(f.start).unwrap_or(usize::MAX),
            end: usize::try_from(f.end).unwrap_or(usize::MAX),
            replacement: &f.replacement,
        })
        .collect();
    let result = apply_edits(&text, &edits);
    for o in &result.overlaps {
        let mut w = Warning::new(
            "fix_overlap",
            format!(
                "{rel}: the fixes of rules {} and {} overlap; neither was applied",
                o.first_rule, o.second_rule
            ),
        )
        .with_rule_id(o.first_rule.clone());
        if let Ok(p) = bellu_scan_finding::RelPath::parse(rel) {
            w = w.with_file(p);
        }
        warnings.push(w);
    }
    if result.invalid > 0 {
        warnings.push(skipped(
            rel,
            &format!("{} fix(es) point outside the file text", result.invalid),
        ));
    }
    if result.applied == 0 {
        return Ok(0);
    }
    replace_file(&path, &digest, result.text.as_bytes())?;
    Ok(result.applied)
}
/// `root/rel`, after checking that no component below `root` is a symbolic
/// link (a link is never followed, also not to a place inside the target).
fn checked_path(root: &Path, rel: &str) -> Result<PathBuf, String> {
    let mut p = root.to_path_buf();
    if rel.is_empty()
        || rel
            .split('/')
            .any(|c| c.is_empty() || c == "." || c == "..")
    {
        return Err("the path is not a plain relative path".to_owned());
    }
    for c in rel.split('/') {
        p.push(c);
        let m = fs::symlink_metadata(&p).map_err(|e| format!("cannot read {c}: {e}"))?;
        if m.file_type().is_symlink() {
            return Err(format!("`{c}` is a symbolic link"));
        }
    }
    Ok(p)
}
/// Reads a regular file that is the file `symlink_metadata` saw (no link
/// swapped in between the check and the open).
fn read_regular(path: &Path) -> Result<Vec<u8>, String> {
    let before = fs::symlink_metadata(path).map_err(|e| e.to_string())?;
    if !before.is_file() {
        return Err("not a regular file".to_owned());
    }
    let mut f = fs::File::open(path).map_err(|e| e.to_string())?;
    let opened = f.metadata().map_err(|e| e.to_string())?;
    if !same_file(&before, &opened) {
        return Err("the file was replaced while it was read".to_owned());
    }
    let mut buf = Vec::new();
    f.read_to_end(&mut buf).map_err(|e| e.to_string())?;
    Ok(buf)
}
#[cfg(unix)]
fn same_file(a: &fs::Metadata, b: &fs::Metadata) -> bool {
    use std::os::unix::fs::MetadataExt;
    a.dev() == b.dev() && a.ino() == b.ino()
}
#[cfg(not(unix))]
fn same_file(a: &fs::Metadata, b: &fs::Metadata) -> bool {
    a.len() == b.len()
}
/// Writes `new` next to `path` and renames it over `path`, unless the file
/// no longer has the content with digest `expected`.
fn replace_file(path: &Path, expected: &str, new: &[u8]) -> Result<(), String> {
    let meta = fs::symlink_metadata(path).map_err(|e| e.to_string())?;
    let dir = path.parent().ok_or("the file has no directory")?;
    let name = path
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_default();
    let tmp = dir.join(format!(".{name}.bellu-scan-fix.{}.tmp", std::process::id()));
    let write = || -> Result<(), String> {
        let mut f = fs::OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&tmp)
            .map_err(|e| format!("cannot create a temporary file: {e}"))?;
        f.write_all(new).map_err(|e| e.to_string())?;
        f.set_permissions(meta.permissions())
            .map_err(|e| e.to_string())?;
        f.sync_all().map_err(|e| e.to_string())?;
        drop(f);
        // Last check before the swap: the file is still the scanned one.
        if content_digest(&read_regular(path)?) != expected {
            return Err("the file changed since it was scanned".to_owned());
        }
        fs::rename(&tmp, path).map_err(|e| e.to_string())
    };
    let r = write();
    if r.is_err() {
        let _ = fs::remove_file(&tmp);
    }
    r
}
#[cfg(test)]
mod tests {
    use super::*;
    use bellu_scan_finding::{
        CodeDetails, Engine, FingerprintSource, LineRange, NewFinding, RelPath, Severity,
    };
    fn finding(file: &str, rule: &str, text: &str, from: &str, to: &str, new: &str) -> Finding {
        finding_scanned_as(file, rule, text, from, to, new, text.as_bytes())
    }
    /// A Finding made from `scanned` bytes (the digest), with offsets of `text`.
    fn finding_scanned_as(
        file: &str,
        rule: &str,
        text: &str,
        from: &str,
        to: &str,
        new: &str,
        scanned: &[u8],
    ) -> Finding {
        let start = text.find(from).unwrap();
        Finding::new(NewFinding {
            rule_id: rule.to_owned(),
            title: rule.to_owned(),
            description: "d".to_owned(),
            severity: Severity::High,
            file: RelPath::parse(file).unwrap(),
            lines: LineRange::new(1, 1).unwrap(),
            evidence: from.to_owned(),
            fingerprint: FingerprintSource::Snippet(from),
            tags: Vec::new(),
            engines: vec![Engine::Code],
            resolution: None,
            details: Details::Code(CodeDetails {
                language: "python".to_owned(),
                cwe: String::new(),
                trace: Vec::new(),
                context: None,
                fix: Some(FixSuggestion {
                    start: start as u64,
                    end: (start + to.len()) as u64,
                    replacement: new.to_owned(),
                    source_sha256: content_digest(scanned),
                }),
            }),
        })
        .unwrap()
    }
    fn dir(name: &str) -> PathBuf {
        let d = std::env::temp_dir().join(format!("bs-fix-{name}-{}", std::process::id()));
        let _ = fs::remove_dir_all(&d);
        fs::create_dir_all(&d).unwrap();
        d
    }
    #[test]
    fn applies_disjoint_fixes_atomically_and_lists_the_file() {
        let d = dir("ok");
        let text = "a = False\nb = False\n";
        fs::write(d.join("x.py"), text).unwrap();
        let fs_ = [
            finding("x.py", "r1", text, "False", "False", "True"),
            finding("x.py", "r2", text, "b = False", "b = False", "b = True"),
        ];
        let r = apply(&d, &fs_);
        assert_eq!(
            fs::read_to_string(d.join("x.py")).unwrap(),
            "a = True\nb = True\n"
        );
        assert_eq!(r.modified, vec![("x.py".to_owned(), 2)]);
        assert!(r.warnings.is_empty());
        assert!(r.render().contains("modified x.py (2)"));
        let leftovers: Vec<_> = fs::read_dir(&d).unwrap().collect();
        assert_eq!(leftovers.len(), 1, "no temporary file stays");
        fs::remove_dir_all(&d).unwrap();
    }
    #[test]
    fn overlapping_fixes_apply_neither_and_warn_with_both_rules() {
        let d = dir("overlap");
        let text = "a = False\n";
        fs::write(d.join("x.py"), text).unwrap();
        let fs_ = [
            finding("x.py", "r.one", text, "a = False", "a = False", "a = True"),
            finding("x.py", "r.two", text, "False", "False", "None"),
        ];
        let r = apply(&d, &fs_);
        assert_eq!(fs::read_to_string(d.join("x.py")).unwrap(), text);
        assert!(r.modified.is_empty());
        assert_eq!(r.warnings.len(), 1);
        let w = &r.warnings[0];
        assert_eq!(w.code, "fix_overlap");
        assert!(
            w.message.contains("x.py")
                && w.message.contains("r.one")
                && w.message.contains("r.two")
        );
        fs::remove_dir_all(&d).unwrap();
    }
    #[test]
    fn a_changed_file_is_skipped() {
        let d = dir("changed");
        let text = "a = False\n";
        fs::write(d.join("x.py"), "a = False  # edited\n").unwrap();
        let r = apply(&d, &[finding("x.py", "r1", text, "False", "False", "True")]);
        assert_eq!(
            fs::read_to_string(d.join("x.py")).unwrap(),
            "a = False  # edited\n"
        );
        assert_eq!(r.warnings[0].code, "fix_skipped");
        assert!(r.modified.is_empty());
        fs::remove_dir_all(&d).unwrap();
    }
    #[cfg(unix)]
    #[test]
    fn symbolic_links_are_never_followed() {
        let d = dir("link");
        let outside = dir("link-outside");
        let text = "a = False\n";
        fs::write(outside.join("t.py"), text).unwrap();
        std::os::unix::fs::symlink(outside.join("t.py"), d.join("file.py")).unwrap();
        std::os::unix::fs::symlink(&outside, d.join("sub")).unwrap();
        let fs_ = [
            finding("file.py", "r1", text, "False", "False", "True"),
            finding("sub/t.py", "r1", text, "False", "False", "True"),
        ];
        let r = apply(&d, &fs_);
        assert_eq!(fs::read_to_string(outside.join("t.py")).unwrap(), text);
        assert!(r.modified.is_empty());
        assert_eq!(r.warnings.len(), 2);
        assert!(
            r.warnings
                .iter()
                .all(|w| w.message.contains("symbolic link"))
        );
        fs::remove_dir_all(&d).unwrap();
        fs::remove_dir_all(&outside).unwrap();
    }
    #[cfg(unix)]
    #[test]
    fn keeps_the_file_mode() {
        use std::os::unix::fs::PermissionsExt;
        let d = dir("mode");
        let text = "a = False\n";
        fs::write(d.join("x.sh"), text).unwrap();
        fs::set_permissions(d.join("x.sh"), fs::Permissions::from_mode(0o750)).unwrap();
        apply(&d, &[finding("x.sh", "r1", text, "False", "False", "True")]);
        let mode = fs::metadata(d.join("x.sh")).unwrap().permissions().mode() & 0o777;
        assert_eq!(mode, 0o750);
        fs::remove_dir_all(&d).unwrap();
    }
    #[test]
    fn a_file_that_is_not_utf8_is_skipped() {
        let d = dir("utf8");
        let bytes = b"a = False \xff\n";
        fs::write(d.join("x.py"), bytes).unwrap();
        let f = finding_scanned_as(
            "x.py",
            "r1",
            "a = False \n",
            "False",
            "False",
            "True",
            bytes,
        );
        let r = apply(&d, &[f]);
        assert_eq!(r.warnings[0].code, "fix_skipped");
        assert_eq!(fs::read(d.join("x.py")).unwrap(), bytes);
        fs::remove_dir_all(&d).unwrap();
    }
}
