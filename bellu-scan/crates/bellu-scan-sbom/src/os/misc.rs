//! Homebrew, snap, flatpak and winget.
use bellu_scan_finding::Relationship;
use serde_json::Value as Json;

use super::MAX_PACKAGES;
use super::sqlite::{Db, Value};
use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{parse_json_lenient, text_of};

/// Homebrew: `Cellar/<name>/<version>/INSTALL_RECEIPT.json`. Name and version
/// come from the path (the version directory keeps Homebrew's `_<revision>`).
/// The receipt tells why the formula is installed. Casks are not read.
pub fn parse_brew(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let segs: Vec<&str> = ctx.path.split('/').collect();
    let Some(i) = segs.iter().position(|s| *s == "Cellar") else {
        return b;
    };
    let (Some(name), Some(version)) = (segs.get(i + 1), segs.get(i + 2)) else {
        return b;
    };
    let mut rel = Relationship::Unknown;
    match parse_json_lenient(&text_of(content)) {
        Ok((v, _)) => {
            let flag = |k: &str| v.get(k).and_then(Json::as_bool);
            if flag("installed_on_request") == Some(true) {
                rel = Relationship::Direct;
            } else if flag("installed_as_dependency") == Some(true) {
                rel = Relationship::Transitive;
            }
        }
        Err(e) => b.warn(format!("receipt is not valid JSON: {e}")),
    }
    b.add(RawPkg::new("brew", name, version, rel));
    b
}

/// A YAML scalar as text (`version: 1.0` is a number to a YAML reader).
fn scalar(v: Option<&serde_yaml_ng::Value>) -> String {
    match v {
        Some(serde_yaml_ng::Value::String(s)) => s.trim().to_owned(),
        Some(serde_yaml_ng::Value::Number(n)) => n.to_string(),
        _ => String::new(),
    }
}

/// snap: `meta/snap.yaml` of an installed snap.
pub fn parse_snap(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let doc: serde_yaml_ng::Value = match serde_yaml_ng::from_str(&text_of(content)) {
        Ok(d) => d,
        Err(e) => {
            b.fail(format!("snap.yaml: {e}"));
            return b;
        }
    };
    let name = scalar(doc.get("name"));
    let version = scalar(doc.get("version"));
    if name.is_empty() || version.is_empty() {
        b.fail("snap.yaml has no name or version");
        return b;
    }
    let arch = doc
        .get("architectures")
        .and_then(|a| a.as_sequence())
        .and_then(|a| a.first())
        .map(|a| scalar(Some(a)))
        .unwrap_or_default();
    b.add(RawPkg::new("snap", &name, &version, Relationship::Unknown).qualifier("arch", &arch));
    b
}

/// flatpak: the AppStream `*.metainfo.xml` an application exports. The path
/// `flatpak/app/<id>/<arch>/<branch>/<commit>/export/...` gives arch, branch
/// and commit; the newest `<release version=...>` gives the version.
pub fn parse_flatpak(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let (root, err) = crate::xml::parse(&text_of(content));
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(c) = root.child("component") else {
        return b;
    };
    let id = c.child_text("id").unwrap_or_default();
    let id = id.strip_suffix(".desktop").unwrap_or(&id).to_owned();
    let version = c
        .child("releases")
        .and_then(|r| r.children_named("release").find_map(|x| x.attr("version")))
        .unwrap_or("")
        .to_owned();
    if id.is_empty() || version.is_empty() {
        b.warn("metainfo has no component id or release version; the application is not listed");
        return b;
    }
    let segs: Vec<&str> = ctx.path.split('/').collect();
    let at = segs.windows(2).position(|w| w == ["flatpak", "app"]);
    let part = |n: usize| at.and_then(|i| segs.get(i + 2 + n)).copied().unwrap_or("");
    b.add(
        RawPkg::new("flatpak", &id, &version, Relationship::Unknown)
            .qualifier("arch", part(1))
            .qualifier("branch", part(2))
            .qualifier("commit", part(3)),
    );
    b
}

/// winget: the `installed.db` SQLite database. `manifest` rows point into
/// `ids`, `versions` and `channels` by rowid.
pub fn parse_winget(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let db = match Db::open(content) {
        Ok(d) => d,
        Err(e) => {
            b.fail(format!("winget database: {e}"));
            return b;
        }
    };
    super::rpm::warn_wal(ctx, &db, &mut b);
    let lookup =
        |table: &str, column: &str| -> Result<std::collections::HashMap<i64, String>, String> {
            let t = db.table(table)?;
            let c = t
                .col(column)
                .ok_or_else(|| format!("{table} has no {column} column"))?;
            let mut m = std::collections::HashMap::new();
            db.rows(&t, MAX_PACKAGES, &mut |rowid, row| {
                if let Some(Value::Text(s)) = row.get(c) {
                    m.insert(rowid, s.clone());
                }
                true
            })?;
            Ok(m)
        };
    let mut run = || -> Result<(), String> {
        let ids = lookup("ids", "id")?;
        let versions = lookup("versions", "version")?;
        let manifest = db.table("manifest")?;
        let (Some(id_c), Some(ver_c)) = (manifest.col("id"), manifest.col("version")) else {
            return Err("manifest has no id or version column".to_owned());
        };
        db.rows(&manifest, MAX_PACKAGES, &mut |_, row| {
            let get = |c: usize, m: &std::collections::HashMap<i64, String>| match row.get(c) {
                Some(Value::Int(r)) => m.get(r).cloned(),
                _ => None,
            };
            if let (Some(id), Some(v)) = (get(id_c, &ids), get(ver_c, &versions)) {
                b.add(RawPkg::new("winget", &id, &v, Relationship::Unknown));
            }
            true
        })
    };
    if let Err(e) = run() {
        b.fail(format!("winget database: {e}"));
    }
    b
}
