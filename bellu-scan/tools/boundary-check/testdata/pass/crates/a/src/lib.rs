//! Fixture: every reference stays inside the fixture root.
// ../../../../outside in a comment is ignored.
/* "../../../../outside" in a block comment is ignored. */
const DATA: &str = include_str!("../data.txt");
const SCHEMA: &[u8] = include_bytes!(concat!(env!("CARGO_MANIFEST_DIR"), "/../../schema/report.json"));
include!(concat!(env!("OUT_DIR"), "/generated.rs"));

#[path = "../m.rs"]
mod m;

pub fn is_parent(seg: &str) -> bool {
    seg == ".."
}

pub fn samples() -> [&'static str; 3] {
    [
        "../../../../etc/passwd", // boundary-check: allow
        "/etc/passwd",
        r#"a "quoted" ../.. path"#,
    ]
}

pub fn quote() -> char {
    '"'
}
