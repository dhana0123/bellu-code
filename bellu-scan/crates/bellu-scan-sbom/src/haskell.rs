//! Haskell `stack.yaml.lock` and `cabal.project.freeze` (Req 11.12).
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{indent_of, text_of};

const ECO: &str = "hackage";

/// Splits `name-1.2.3` at the last `-` that is followed by a digit.
fn split_name_version(s: &str) -> Option<(&str, &str)> {
    let mut at = None;
    for (i, _) in s.match_indices('-') {
        if s[i + 1..].starts_with(|c: char| c.is_ascii_digit()) {
            at = Some(i);
        }
    }
    let i = at?;
    Some((&s[..i], &s[i + 1..]))
}

/// `stack.yaml.lock`: each `completed:` entry names the resolved package as
/// `hackage: name-version@sha256:...`. A truncated entry is read only when it is
/// complete up to the `hackage:` line, which carries everything needed.
pub fn parse_stack_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut section = "";
    let mut seen_header = false;
    for line in text.lines() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        seen_header = true;
        if indent_of(line) == 0 {
            section = t.trim_end_matches(':');
            continue;
        }
        if section != "packages" {
            continue;
        }
        // `hackage: name-1.0@sha256:..,size` appears under both `original` (the
        // user's spec) and `completed` (the resolved one). Both name a version
        // here; the dedupe in the builder keeps one.
        let Some(v) = t.trim_start_matches("- ").strip_prefix("hackage: ") else {
            continue;
        };
        let v = v.trim().trim_matches('"');
        let spec = v.split('@').next().unwrap_or(v);
        match split_name_version(spec) {
            Some((n, ver)) if !n.is_empty() => {
                b.add(RawPkg::new(ECO, n, ver, Relationship::Unknown));
            }
            // `original: hackage: name` without a version: not a pin.
            _ => {}
        }
    }
    if !seen_header {
        b.fail("empty stack.yaml.lock");
    }
    b
}

/// `cabal.project.freeze`: `constraints: any.base ==4.14.3.0, any.text ==2.0, foo +flag`.
/// Only exact `==` constraints name a version; flag lines and ranges do not.
pub fn parse_cabal_freeze(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut in_constraints = false;
    for line in text.lines() {
        let t = line.split("--").next().unwrap_or("").trim();
        if t.is_empty() {
            continue;
        }
        let body = if let Some(rest) = t.strip_prefix("constraints:") {
            in_constraints = true;
            rest
        } else if in_constraints && line.starts_with([' ', '\t']) {
            t
        } else {
            in_constraints = false;
            continue;
        };
        for item in body.split(',') {
            let item = item.trim();
            let Some((lhs, rhs)) = item.split_once("==") else {
                continue;
            };
            let name = lhs.trim().trim_start_matches("any.");
            // `pkg:setup.Cabal` style qualified constraints are build-tool pins.
            if name.contains(':') || name.is_empty() {
                continue;
            }
            let ver = rhs.trim();
            if ver.starts_with(|c: char| c.is_ascii_digit()) && !ver.contains('*') {
                b.add(RawPkg::new(ECO, name, ver, Relationship::Unknown));
            }
        }
    }
    b
}
