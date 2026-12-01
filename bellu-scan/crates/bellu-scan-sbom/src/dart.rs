//! Dart `pubspec.lock` (Req 11.12): a hand-written reader for the fixed
//! two-space layout the pub tool writes. An entry counts once its `version`
//! line, the last key of an entry, has been read, so a cut file loses only
//! the entry it was cut in.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{indent_of, key_value, text_of, unquote};

const ECO: &str = "pub";
const DEFAULT_HOST: &str = "https://pub.dev";

#[derive(Default)]
struct Entry {
    name: String,
    dependency: String,
    source: String,
    url: String,
    git_ref: String,
    path: String,
}

fn finish(b: &mut Builder, e: &Entry, version: &str) {
    match e.source.as_str() {
        // A path or SDK package is the project itself or the toolchain, not
        // a published package.
        "path" | "sdk" => return,
        _ => {}
    }
    let direct = e.dependency.starts_with("direct");
    let rel = if direct {
        Relationship::Direct
    } else {
        Relationship::Transitive
    };
    let mut p = RawPkg::new(ECO, &e.name, version, rel).dev(e.dependency == "direct dev");
    match e.source.as_str() {
        "git" if !e.url.is_empty() => {
            let at = if e.git_ref.is_empty() {
                String::new()
            } else {
                format!("@{}", e.git_ref)
            };
            p = p.qualifier("vcs_url", &format!("git+{}{at}", e.url));
        }
        _ if !e.url.is_empty() && e.url.trim_end_matches('/') != DEFAULT_HOST => {
            p = p.qualifier("repository_url", &e.url);
        }
        _ => {}
    }
    b.add(p);
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut in_packages = false;
    let mut cur: Option<Entry> = None;
    let mut in_description = false;
    for (i, line) in text.lines().enumerate() {
        if line.trim().is_empty() || line.trim_start().starts_with('#') {
            continue;
        }
        let ind = indent_of(line);
        if ind == 0 {
            in_packages = line.trim() == "packages:";
            cur = None;
            continue;
        }
        if !in_packages {
            continue;
        }
        let Some((key, value)) = key_value(line) else {
            b.fail(format!("line {}: expected `key: value`", i + 1));
            break;
        };
        match ind {
            2 => {
                cur = Some(Entry {
                    name: key.to_owned(),
                    ..Entry::default()
                });
                in_description = false;
            }
            4 => {
                in_description = key == "description";
                let Some(e) = cur.as_mut() else { continue };
                let Some(v) = unquote(value) else {
                    b.fail(format!("line {}: unterminated string", i + 1));
                    break;
                };
                match key {
                    "dependency" => e.dependency = v.to_owned(),
                    "source" => e.source = v.to_owned(),
                    "version" => {
                        if let Some(e) = cur.take() {
                            finish(&mut b, &e, v);
                        }
                    }
                    _ => {}
                }
            }
            6 if in_description => {
                let Some(e) = cur.as_mut() else { continue };
                let v = unquote(value).unwrap_or_default();
                match key {
                    "url" => e.url = v.to_owned(),
                    "resolved-ref" => e.git_ref = v.to_owned(),
                    "path" => e.path = v.to_owned(),
                    _ => {}
                }
            }
            _ => {}
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> ParseCtx<'static> {
        ParseCtx {
            path: "pubspec.lock",
            root: None,
            max_file_size: 1 << 20,
        }
    }

    #[test]
    fn local_path_and_sdk_are_skipped() {
        let t = "packages:\n  a:\n    dependency: \"direct main\"\n    description:\n      path: \"../a\"\n      relative: true\n    source: path\n    version: \"0.0.1\"\n  flutter:\n    dependency: \"direct main\"\n    description: flutter\n    source: sdk\n    version: \"0.0.0\"\n";
        assert!(
            parse_lock(t.as_bytes(), &ctx())
                .finish("pubspec.lock")
                .packages
                .is_empty()
        );
    }

    #[test]
    fn cut_entry_is_dropped() {
        let t = "packages:\n  a:\n    dependency: transitive\n    source: hosted\n    version: \"1.0.0\"\n  b:\n    dependency: transitive\n    source: hosted\n    version: \"2.";
        let b = parse_lock(t.as_bytes(), &ctx());
        assert!(b.error.is_some());
        assert_eq!(b.ids(), ["a@1.0.0"]);
    }
}
