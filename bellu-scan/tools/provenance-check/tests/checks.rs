//! Fixture tests for the provenance checks. Fixtures are built in a temp
//! folder so nothing outside the crate is read.
use bellu_scan_provenance_check::{
    CopyOptions, check_copied, check_names, is_name_allowed, names_in_line,
};
use std::fs;
use std::path::{Path, PathBuf};

fn tmp(tag: &str) -> PathBuf {
    let base = std::env::var_os("TMPDIR")
        .map(PathBuf::from)
        .unwrap_or_else(std::env::temp_dir);
    let d = base.join(format!("provcheck-{tag}-{}", std::process::id()));
    let _ = fs::remove_dir_all(&d);
    fs::create_dir_all(&d).unwrap();
    d
}
fn put(root: &Path, rel: &str, text: &str) {
    let p = root.join(rel);
    fs::create_dir_all(p.parent().unwrap()).unwrap();
    fs::write(p, text).unwrap();
}
fn body(prefix: &str) -> String {
    (0..12)
        .map(|i| format!("    let {prefix}_value_{i} = compute_something({i}, \"{prefix}\");\n"))
        .collect()
}

#[test]
fn name_match_is_word_bounded_and_case_insensitive() {
    assert_eq!(names_in_line("see Trivy docs"), ["trivy"]);
    assert_eq!(names_in_line("rule-from-semgrep.yaml"), ["semgrep"]);
    assert!(names_in_line("sidekicks and syftly").is_empty());
}
#[test]
fn names_flagged_in_source_not_in_allowlisted_paths() {
    let r = tmp("names");
    put(&r, "crates/a/src/lib.rs", "// like gitleaks\n");
    put(&r, "crates/a/tests/t.rs", "// gitleaks\n");
    put(&r, "crates/a/src/tests.rs", "// gitleaks\n");
    put(&r, "PROVENANCE.md", "gitleaks\n");
    put(&r, "bench/x.sh", "grype\n");
    put(&r, "rules/secrets/x.yaml", "id: kics-like\n");
    let rep = check_names(&r).unwrap();
    let files: Vec<_> = rep
        .violations
        .iter()
        .map(|v| v.file.to_string_lossy().into_owned())
        .collect();
    assert_eq!(files, ["crates/a/src/lib.rs", "rules/secrets/x.yaml"]);
    assert!(is_name_allowed("docs/a.txt") && !is_name_allowed("crates/a/src/lib.rs"));
}
#[test]
fn copied_block_is_flagged_and_original_is_not() {
    let (r, refd) = (tmp("own"), tmp("ref"));
    put(
        &refd,
        "tool/src/a.rs",
        &format!("fn a() {{\n{}}}\n", body("alpha")),
    );
    put(
        &r,
        "crates/x/src/copy.rs",
        &format!("fn z() {{\n{}}}\n", body("alpha")),
    );
    put(
        &r,
        "crates/x/src/own.rs",
        &format!("fn z() {{\n{}}}\n", body("beta")),
    );
    let rep = check_copied(&r, &refd, &CopyOptions::default()).unwrap();
    assert!(
        rep.findings.iter().all(|f| f.file.ends_with("copy.rs")),
        "{:?}",
        rep.findings
    );
    assert!(!rep.findings.is_empty());
    assert!(rep.findings[0].reference.ends_with("a.rs"));
}
#[test]
fn allow_list_needs_a_reason() {
    let (r, refd) = (tmp("allow"), tmp("allowref"));
    put(&refd, "t/a.rs", &body("gamma"));
    put(&r, "crates/x/src/c.rs", &body("gamma"));
    let allow = "tools/provenance-check/allow-copied.txt";
    put(&r, allow, "crates/x/src/c.rs |\n");
    assert!(
        !check_copied(&r, &refd, &CopyOptions::default())
            .unwrap()
            .findings
            .is_empty()
    );
    put(&r, allow, "crates/x/src/c.rs | public table\n");
    assert!(
        check_copied(&r, &refd, &CopyOptions::default())
            .unwrap()
            .findings
            .is_empty()
    );
}
