//! OS package databases (Req 11.16): dpkg, apk, rpm (SQLite, Berkeley DB and
//! NDB), pacman, portage, nix, Homebrew, snap, flatpak and winget.
//!
//! The readers work on the files of a root directory (a scanned project, an
//! unpacked image layer or a `--rootfs`). Paths are relative to the Target
//! root, and a database below a sub-directory (`rootfs/var/lib/dpkg/status`)
//! takes its `/etc/os-release` from that sub-directory, never from the host.
//! Nothing in the scanned tree is executed, and every reader is bounded.
use std::collections::HashMap;
use std::path::Path;

use crate::detect::Format;
use crate::model::{Builder, ParseCtx};
use crate::util::{join_rel, read_in_target};

mod apk;
mod dpkg;
mod misc;
mod nix;
mod pacman;
mod portage;
mod rpm;
pub(crate) mod sqlite;

pub(crate) use apk::parse_installed as parse_apk;
pub(crate) use dpkg::parse_status as parse_dpkg;
pub(crate) use misc::{parse_brew, parse_flatpak, parse_snap, parse_winget};
pub(crate) use nix::parse_db as parse_nix;
pub(crate) use pacman::parse_desc as parse_pacman;
pub(crate) use portage::parse_pf as parse_portage;
pub(crate) use rpm::parse_sqlite as parse_rpm_sqlite;
pub(crate) use rpm::{parse_bdb as parse_rpm_bdb, parse_ndb as parse_rpm_ndb};

/// Most packages one database may list.
pub(crate) const MAX_PACKAGES: usize = 200_000;

/// `marker` at the end of `path` on a segment boundary: the length of the
/// root prefix in front of it (`""` or ending with `/`).
fn suffix_at(path: &str, marker: &str) -> Option<usize> {
    if path == marker {
        return Some(0);
    }
    let cut = path.len().checked_sub(marker.len() + 1)?;
    (path.ends_with(marker) && path.as_bytes().get(cut) == Some(&b'/')).then_some(cut + 1)
}

/// The position of `marker` (with a trailing `/`) on a segment boundary.
fn dir_at(path: &str, marker: &str) -> Option<usize> {
    let mut from = 0;
    while let Some(i) = path[from..].find(marker) {
        let at = from + i;
        if at == 0 || path.as_bytes()[at - 1] == b'/' {
            return Some(at);
        }
        from = at + 1;
    }
    None
}

const RPM_DIRS: [&str; 3] = ["var/lib/rpm", "usr/lib/sysimage/rpm", "usr/share/rpm"];

/// The OS package database format of a Target-relative path and the length
/// of the root prefix in front of the database's own path.
pub(crate) fn detect(path: &str) -> Option<(Format, usize)> {
    if let Some(p) = suffix_at(path, "var/lib/dpkg/status") {
        return Some((Format::Dpkg, p));
    }
    if let Some(at) = dir_at(path, "var/lib/dpkg/status.d/") {
        let rest = &path[at + "var/lib/dpkg/status.d/".len()..];
        if !rest.is_empty() && !rest.contains('/') && !rest.ends_with(".md5sums") {
            return Some((Format::Dpkg, at));
        }
    }
    if let Some(p) = suffix_at(path, "lib/apk/db/installed") {
        return Some((Format::Apk, p));
    }
    for d in RPM_DIRS {
        if let Some(p) = suffix_at(path, &format!("{d}/rpmdb.sqlite")) {
            return Some((Format::RpmSqlite, p));
        }
        if let Some(p) = suffix_at(path, &format!("{d}/Packages")) {
            return Some((Format::RpmBdb, p));
        }
        if let Some(p) = suffix_at(path, &format!("{d}/Packages.db")) {
            return Some((Format::RpmNdb, p));
        }
    }
    if let Some(at) = dir_at(path, "var/lib/pacman/local/") {
        let rest = &path[at + "var/lib/pacman/local/".len()..];
        if rest
            .strip_suffix("/desc")
            .is_some_and(|d| !d.is_empty() && !d.contains('/'))
        {
            return Some((Format::Pacman, at));
        }
    }
    if let Some(at) = dir_at(path, "var/db/pkg/") {
        let rest: Vec<&str> = path[at + "var/db/pkg/".len()..].split('/').collect();
        if rest.len() == 3 && rest[2] == "PF" && !rest[0].is_empty() && !rest[1].is_empty() {
            return Some((Format::Portage, at));
        }
    }
    if let Some(p) = suffix_at(path, "nix/var/nix/db/db.sqlite") {
        return Some((Format::NixDb, p));
    }
    let segs: Vec<&str> = path.split('/').collect();
    if let Some(i) = segs.iter().position(|s| *s == "Cellar")
        && segs.len() == i + 4
        && segs[i + 3] == "INSTALL_RECEIPT.json"
        && !segs[i + 1].is_empty()
        && !segs[i + 2].is_empty()
    {
        return Some((Format::Brew, 0));
    }
    if suffix_at(path, "meta/snap.yaml").is_some() {
        return Some((Format::Snap, 0));
    }
    if path.ends_with(".metainfo.xml")
        && dir_at(path, "flatpak/app/").is_some()
        && path.contains("/export/share/metainfo/")
    {
        return Some((Format::Flatpak, 0));
    }
    if suffix_at(path, "installed.db").is_some() {
        let lower = path.to_ascii_lowercase();
        if lower.contains("/microsoft.desktopappinstaller_8wekyb3d8bbwe/")
            || lower.contains("/storeedgefd/")
        {
            return Some((Format::WingetDb, 0));
        }
    }
    None
}

/// The root prefix of `path` for the OS database formats.
pub(crate) fn root_prefix(path: &str) -> &str {
    detect(path).map_or("", |(_, n)| &path[..n])
}

/// `distro` qualifier value from the text of an os-release file:
/// `<ID>-<VERSION_ID>`, or `<ID>` when the release has no version (rolling
/// releases, Debian testing).
pub(crate) fn distro_from_os_release(text: &str) -> Option<String> {
    if text.len() > 64 * 1024 {
        return None;
    }
    let (mut id, mut version) = (None, None);
    for line in text.lines() {
        let line = line.trim();
        if line.starts_with('#') {
            continue;
        }
        let Some((k, v)) = line.split_once('=') else {
            continue;
        };
        let v = v.trim();
        let v = v
            .strip_prefix('"')
            .and_then(|r| r.strip_suffix('"'))
            .or_else(|| v.strip_prefix('\'').and_then(|r| r.strip_suffix('\'')))
            .unwrap_or(v);
        match k.trim() {
            "ID" => id = Some(v.to_ascii_lowercase()),
            "VERSION_ID" => version = Some(v.to_owned()),
            _ => {}
        }
    }
    let ok = |s: &str| {
        !s.is_empty()
            && s.chars()
                .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '-' | '+'))
    };
    let id = id.filter(|i| ok(i))?;
    match version.filter(|v| ok(v)) {
        Some(v) => Some(format!("{id}-{v}")),
        None => Some(id),
    }
}

/// The distribution of the root directory `prefix` (relative to the Target
/// root): `etc/os-release`, then `usr/lib/os-release`. Both are read inside
/// the Target; a symlink that leaves it is not followed, so the host's file
/// is never used.
pub(crate) fn distro_of(ctx: &ParseCtx<'_>, prefix: &str) -> Option<String> {
    ctx.root?;
    for rel in ["etc/os-release", "usr/lib/os-release"] {
        if let Ok(Some(bytes)) = read_in_target(ctx, &join_rel(prefix.trim_end_matches('/'), rel))
            && let Some(d) = distro_from_os_release(&String::from_utf8_lossy(&bytes))
        {
            return Some(d);
        }
    }
    None
}

/// The `distro` of the database at `ctx.path`, with one warning when it
/// cannot be found.
pub(crate) fn distro_for(ctx: &ParseCtx<'_>, b: &mut Builder) -> Option<String> {
    let d = distro_of(ctx, root_prefix(ctx.path));
    if d.is_none() && ctx.root.is_some() {
        b.warn(
            "no readable os-release file next to this database; packages get no `distro` qualifier and are not matched against OS advisories",
        );
    }
    d
}

/// Dependency edges from names to the package that provides them. Each
/// `wants` entry is a package id and its requirement groups; inside a group
/// the first alternative that resolves wins.
pub(crate) fn link(
    b: &mut Builder,
    provides: &HashMap<String, String>,
    wants: &[(String, Vec<Vec<String>>)],
) {
    for (id, groups) in wants {
        for group in groups {
            if let Some(target) = group.iter().find_map(|n| provides.get(n)) {
                b.edge(id, target);
            }
        }
    }
}

/// Adds `name` to the provider map unless a package already provides it.
pub(crate) fn provide(map: &mut HashMap<String, String>, name: &str, id: &str) {
    if !name.is_empty() {
        map.entry(name.to_owned()).or_insert_with(|| id.to_owned());
    }
}

/// The skipped-entry count as one warning.
pub(crate) fn warn_skipped(b: &mut Builder, what: &str, n: usize) {
    if n > 0 {
        b.warn(format!(
            "{n} {what} entries without a name or version were skipped"
        ));
    }
}

/// Reads every OS package database below `root`, at the known locations of
/// a root file system, and returns one [`crate::Parsed`] per database file.
/// Used by the image and `--rootfs` readers; nothing is executed and no
/// symlink that leaves `root` is followed. `max_file_size` bounds every read.
pub fn catalog_root(root: &Path, max_file_size: u64) -> Vec<(String, crate::Parsed)> {
    let mut files: Vec<String> = Vec::new();
    let mut fixed = vec![
        "var/lib/dpkg/status".to_owned(),
        "lib/apk/db/installed".to_owned(),
        "nix/var/nix/db/db.sqlite".to_owned(),
    ];
    for d in RPM_DIRS {
        for f in ["rpmdb.sqlite", "Packages", "Packages.db"] {
            fixed.push(format!("{d}/{f}"));
        }
    }
    files.extend(fixed);
    let list = |rel: &str| -> Vec<String> {
        let Ok(rd) = std::fs::read_dir(root.join(rel)) else {
            return Vec::new();
        };
        let mut names: Vec<String> = rd
            .filter_map(Result::ok)
            .filter_map(|e| e.file_name().into_string().ok())
            .collect();
        names.sort();
        names.truncate(MAX_PACKAGES);
        names
    };
    for n in list("var/lib/dpkg/status.d") {
        if !n.ends_with(".md5sums") {
            files.push(format!("var/lib/dpkg/status.d/{n}"));
        }
    }
    for n in list("var/lib/pacman/local") {
        files.push(format!("var/lib/pacman/local/{n}/desc"));
    }
    for cat in list("var/db/pkg") {
        for pf in list(&format!("var/db/pkg/{cat}")) {
            files.push(format!("var/db/pkg/{cat}/{pf}/PF"));
        }
    }
    let mut out = Vec::new();
    for rel in files {
        let ctx = ParseCtx {
            path: &rel,
            root: Some(root),
            max_file_size,
        };
        let Some((format, _)) = detect(&rel) else {
            continue;
        };
        let Ok(Some(bytes)) = read_in_target(&ctx, &rel) else {
            continue;
        };
        out.push((rel.clone(), crate::parse_file(format, &bytes, &ctx)));
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detects_by_path() {
        let f = |p: &str| detect(p).map(|(f, n)| (f, p[..n].to_owned()));
        assert_eq!(
            f("var/lib/dpkg/status"),
            Some((Format::Dpkg, String::new()))
        );
        assert_eq!(
            f("img/rootfs/var/lib/dpkg/status"),
            Some((Format::Dpkg, "img/rootfs/".to_owned()))
        );
        assert_eq!(f("myvar/lib/dpkg/status"), None);
        assert_eq!(
            f("var/lib/dpkg/status.d/libc6"),
            Some((Format::Dpkg, String::new()))
        );
        assert_eq!(f("var/lib/dpkg/status.d/libc6.md5sums"), None);
        assert_eq!(f("var/lib/dpkg/status.d/a/b"), None);
        assert_eq!(f("lib/apk/db/installed").map(|x| x.0), Some(Format::Apk));
        assert_eq!(
            f("usr/lib/sysimage/rpm/rpmdb.sqlite").map(|x| x.0),
            Some(Format::RpmSqlite)
        );
        assert_eq!(f("var/lib/rpm/Packages").map(|x| x.0), Some(Format::RpmBdb));
        assert_eq!(
            f("var/lib/rpm/Packages.db").map(|x| x.0),
            Some(Format::RpmNdb)
        );
        assert_eq!(f("var/lib/rpm/Basenames"), None);
        assert_eq!(
            f("var/lib/pacman/local/bash-5.2-1/desc").map(|x| x.0),
            Some(Format::Pacman)
        );
        assert_eq!(f("var/lib/pacman/local/bash-5.2-1/files"), None);
        assert_eq!(
            f("var/db/pkg/dev-lang/python-3.11.6/PF").map(|x| x.0),
            Some(Format::Portage)
        );
        assert_eq!(f("var/db/pkg/dev-lang/PF"), None);
        assert_eq!(
            f("nix/var/nix/db/db.sqlite").map(|x| x.0),
            Some(Format::NixDb)
        );
        assert_eq!(
            f("opt/homebrew/Cellar/wget/1.21/INSTALL_RECEIPT.json").map(|x| x.0),
            Some(Format::Brew)
        );
        assert_eq!(
            f("opt/homebrew/Cellar/wget/1.21/bin/INSTALL_RECEIPT.json"),
            None
        );
        assert_eq!(
            f("snap/core/1/meta/snap.yaml").map(|x| x.0),
            Some(Format::Snap)
        );
        assert_eq!(f("meta/snap.yaml").map(|x| x.0), Some(Format::Snap));
        assert_eq!(
            f("var/lib/flatpak/app/org.x.Y/x86_64/stable/abc/export/share/metainfo/org.x.Y.metainfo.xml")
                .map(|x| x.0),
            Some(Format::Flatpak)
        );
        assert_eq!(
            f("Users/a/AppData/Local/Packages/Microsoft.DesktopAppInstaller_8wekyb3d8bbwe/LocalState/installed.db")
                .map(|x| x.0),
            Some(Format::WingetDb)
        );
        assert_eq!(f("x/installed.db"), None);
    }

    #[test]
    fn os_release_to_distro() {
        let d = distro_from_os_release;
        assert_eq!(
            d("NAME=\"Debian GNU/Linux\"\nID=debian\nVERSION_ID=\"12\"\n").as_deref(),
            Some("debian-12")
        );
        assert_eq!(
            d("ID=alpine\nVERSION_ID=3.19.1\n").as_deref(),
            Some("alpine-3.19.1")
        );
        assert_eq!(d("ID=arch\nBUILD_ID=rolling\n").as_deref(), Some("arch"));
        assert_eq!(
            d("ID='Ubuntu'\nVERSION_ID='22.04'").as_deref(),
            Some("ubuntu-22.04")
        );
        assert_eq!(d("ID=\"a b\"\n"), None);
        assert_eq!(d("# ID=x\nNAME=y\n"), None);
        assert_eq!(d("ID=x\nVERSION_ID=\"1 2\"\n").as_deref(), Some("x"));
    }
}
