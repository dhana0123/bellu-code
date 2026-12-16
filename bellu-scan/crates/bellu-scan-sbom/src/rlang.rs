//! R `renv.lock` (Req 11.12). Repository (CRAN, Bioconductor) packages become
//! `cran` packages; GitHub packages are `github` packages at their commit.
use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{parse_json_lenient, text_of};

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (doc, err) = match parse_json_lenient(&text) {
        Ok(v) => v,
        Err(e) => {
            b.fail(e);
            return b;
        }
    };
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(pkgs) = doc.get("Packages").and_then(Value::as_object) else {
        if b.error.is_none() {
            b.fail("no `Packages` object");
        }
        return b;
    };
    for (key, p) in pkgs {
        let s = |k: &str| p.get(k).and_then(Value::as_str).filter(|s| !s.is_empty());
        let name = s("Package").unwrap_or(key);
        let Some(version) = s("Version") else {
            continue;
        };
        // Every entry renv writes has a Source; one without it was cut.
        let Some(source) = s("Source") else {
            continue;
        };
        match source {
            // A package built from a local directory or tarball is not published.
            "Local" => {}
            "GitHub" => match (s("RemoteUsername"), s("RemoteRepo"), s("RemoteSha")) {
                (Some(u), Some(r), Some(sha)) => {
                    b.add(RawPkg::new(
                        "github",
                        &format!("{u}/{r}"),
                        sha,
                        Relationship::Unknown,
                    ));
                }
                _ => b.add(RawPkg::new("cran", name, version, Relationship::Unknown)),
            },
            _ => b.add(RawPkg::new("cran", name, version, Relationship::Unknown)),
        }
    }
    b
}
