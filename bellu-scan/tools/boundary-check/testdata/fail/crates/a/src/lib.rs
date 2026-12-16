//! Fixture: each marked line leaves the fixture root.
const SECRET: &str = include_str!("../../../../secret.txt");
const SHADOW: &[u8] = include_bytes!("/etc/shadow");
include!(concat!(env!("CARGO_MANIFEST_DIR"), "/../../../x.rs"));

#[path = "../../../../m.rs"]
mod m;

const P: &str = "../../../x";
