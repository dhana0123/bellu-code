//! Nix: the `ValidPaths` table of `nix/var/nix/db/db.sqlite`. A store path
//! is `/nix/store/<32 character hash>-<name>[-<version>][-<output>]`.
use bellu_scan_finding::Relationship;

use super::MAX_PACKAGES;
use super::sqlite::Db;
use crate::model::{Builder, ParseCtx, RawPkg};

const ECO: &str = "nix";
/// Derivation outputs that Nix appends to a name.
const OUTPUTS: [&str; 9] = [
    "bin", "dev", "out", "doc", "man", "lib", "info", "static", "debug",
];

fn is_hash(h: &str) -> bool {
    h.len() == 32
        && h.bytes().all(|c| {
            c.is_ascii_digit()
                || (c.is_ascii_lowercase() && !matches!(c, b'e' | b'o' | b'u' | b't'))
        })
}

/// (hash, name, version, output) of a store path, `None` when the path is
/// not a package with a version (`.drv` files, sources, patches).
pub(crate) fn split_store_path(path: &str) -> Option<(&str, String, String, Option<&'static str>)> {
    let base = path.strip_prefix("/nix/store/")?;
    if base.contains('/') {
        return None;
    }
    let (hash, rest) = base.split_once('-')?;
    if !is_hash(hash) || rest.ends_with(".drv") {
        return None;
    }
    // The version starts at the first `-` followed by a digit.
    let bytes = rest.as_bytes();
    let at = (1..bytes.len()).find(|i| bytes[*i - 1] == b'-' && bytes[*i].is_ascii_digit())?;
    let name = &rest[..at - 1];
    let mut version = &rest[at..];
    let mut output = None;
    if let Some((v, o)) = version.rsplit_once('-')
        && let Some(known) = OUTPUTS.iter().find(|k| **k == o)
    {
        version = v;
        output = Some(*known);
    }
    if name.is_empty() || version.is_empty() {
        return None;
    }
    Some((hash, name.to_owned(), version.to_owned(), output))
}

pub fn parse_db(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let db = match Db::open(content) {
        Ok(d) => d,
        Err(e) => {
            b.fail(format!("nix database: {e}"));
            return b;
        }
    };
    let table = match db.table("ValidPaths") {
        Ok(t) => t,
        Err(e) => {
            b.fail(format!("nix database: {e}"));
            return b;
        }
    };
    let Some(col) = table.col("path") else {
        b.fail("nix database: ValidPaths has no path column");
        return b;
    };
    super::rpm::warn_wal(ctx, &db, &mut b);
    let mut skipped = 0usize;
    let r = db.rows(&table, MAX_PACKAGES, &mut |_, row| {
        let Some(path) = row.get(col).and_then(|v| v.text()) else {
            return true;
        };
        match split_store_path(path) {
            Some((hash, name, version, output)) => {
                let mut p = RawPkg::new(ECO, &name, &version, Relationship::Unknown)
                    .qualifier("hash", hash);
                if let Some(o) = output {
                    p = p.qualifier("output", o);
                }
                p.id = format!("{hash}-{name}@{version}");
                b.add(p);
            }
            // Derivations, sources and patches are normal store entries.
            None if path.ends_with(".drv") => {}
            None => skipped += 1,
        }
        true
    });
    if let Err(e) = r {
        b.fail(format!("nix database: {e}"));
    }
    if skipped > 0 {
        b.warn(format!(
            "{skipped} store paths without a version were skipped"
        ));
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    const H: &str = "0123456789abcdfghijklmnpqrsvwxyz";

    #[test]
    fn store_paths() {
        let s = |n: &str| {
            split_store_path(&format!("/nix/store/{H}-{n}")).map(|(_, a, b, c)| (a, b, c))
        };
        assert_eq!(
            s("glibc-2.38-27"),
            Some(("glibc".to_owned(), "2.38-27".to_owned(), None))
        );
        assert_eq!(
            s("openssl-3.0.12-dev"),
            Some(("openssl".to_owned(), "3.0.12".to_owned(), Some("dev")))
        );
        assert_eq!(
            s("python3-3.11.6"),
            Some(("python3".to_owned(), "3.11.6".to_owned(), None))
        );
        assert_eq!(s("foo.drv"), None);
        assert_eq!(s("source"), None);
        assert_eq!(s("hello-2.12.drv"), None);
        assert_eq!(split_store_path("/nix/store/short-foo-1.0"), None);
        assert_eq!(
            split_store_path(&format!("/nix/store/{H}-foo-1.0/bin")),
            None
        );
    }
}
