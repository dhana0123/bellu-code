//! OS package databases (Req 11.16, task 21.44): purl qualifiers, the
//! os-release lookup inside the Target, and hostile database files.
use std::fs;
use std::path::{Path, PathBuf};

use bellu_scan_sbom::{Format, ParseCtx, Parsed, catalog_root, detect, parse_file};

fn fixture(name: &str) -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("tests/fixtures")
        .join(name)
}

fn parse(root: &Path, rel: &str) -> Parsed {
    let bytes = fs::read(root.join(rel)).unwrap();
    let ctx = ParseCtx {
        path: rel,
        root: Some(root),
        max_file_size: 64 * 1024 * 1024,
    };
    parse_file(detect(rel, true).unwrap(), &bytes, &ctx)
}

fn purl_of<'a>(p: &'a Parsed, name: &str) -> Vec<&'a str> {
    p.packages
        .iter()
        .filter(|k| k.name == name)
        .map(|k| k.purl.as_str())
        .collect()
}

#[test]
fn dpkg_qualifiers() {
    let p = parse(&fixture("os_dpkg"), "var/lib/dpkg/status");
    let libc = purl_of(&p, "libc6");
    assert_eq!(libc.len(), 1);
    assert!(libc[0].starts_with("pkg:deb/libc6@"), "{}", libc[0]);
    for q in [
        "arch=amd64",
        "distro=debian-12",
        "upstream=glibc%20%282.36-9%2Bdeb12u4%29",
    ] {
        assert!(libc[0].contains(q), "{} lacks {q}", libc[0]);
    }
    // A package without a `Source` field has no upstream.
    assert!(!purl_of(&p, "mawk")[0].contains("upstream"));
    // Same name and version, two architectures: two packages.
    let ssl = purl_of(&p, "libssl3");
    assert_eq!(ssl.len(), 2);
    assert!(ssl.iter().any(|s| s.contains("arch=i386")));
    assert!(ssl.iter().all(|s| s.contains("upstream=openssl")));
    assert!(p.packages.iter().all(|k| k.ecosystem == "deb"));
}

#[test]
fn apk_rpm_pacman_portage_qualifiers() {
    let p = parse(&fixture("os_apk"), "lib/apk/db/installed");
    let ssl = purl_of(&p, "libssl3")[0];
    assert!(
        ssl.contains("distro=alpine-3.19.1") && ssl.contains("upstream=openssl"),
        "{ssl}"
    );
    assert_eq!(
        p.packages
            .iter()
            .find(|k| k.name == "libssl3")
            .unwrap()
            .licenses,
        ["Apache-2.0"]
    );

    for (dir, rel, distro) in [
        (
            "os_rpm_sqlite",
            "usr/lib/sysimage/rpm/rpmdb.sqlite",
            "distro=fedora-38",
        ),
        (
            "os_rpm_ndb",
            "var/lib/rpm/Packages.db",
            "distro=opensuse-leap-15.5",
        ),
        ("os_rpm_bdb", "var/lib/rpm/Packages", "distro=centos-7"),
    ] {
        let p = parse(&fixture(dir), rel);
        assert!(p.error.is_none(), "{dir}: {:?}", p.error);
        let curl = purl_of(&p, "curl");
        assert_eq!(curl.len(), 2, "{dir}: both architectures are listed");
        let x86 = curl.iter().find(|s| s.contains("arch=x86_64")).unwrap();
        assert!(x86.contains(distro), "{dir}: {x86}");
        // The source name comes from SOURCERPM.
        assert!(x86.contains("upstream=curl%20%288.0.1-1.fc38%29"), "{x86}");
        // `(none)` names no source; the key package is not software.
        assert!(!purl_of(&p, "kernel-core")[0].contains("upstream"));
        assert!(purl_of(&p, "gpg-pubkey").is_empty());
        // The 400 provides of kernel-core exceed one page: overflow pages work.
        let ssl = p
            .packages
            .iter()
            .find(|k| k.name == "openssl-libs")
            .unwrap();
        assert_eq!(ssl.version, "1:3.0.7-24.fc38");
        assert_eq!(ssl.licenses, ["ASL 2.0"]);
    }

    let p = parse(
        &fixture("os_pacman"),
        "var/lib/pacman/local/openssl-3.1.4-1/desc",
    );
    let o = purl_of(&p, "openssl")[0];
    assert!(
        o.starts_with("pkg:alpm/openssl@3.1.4-1") && o.contains("distro=arch"),
        "{o}"
    );
    assert_eq!(p.packages[0].licenses, ["Apache-2.0", "OpenSSL"]);

    let p = parse(
        &fixture("os_portage"),
        "var/db/pkg/dev-lang/python-3.11.6-r1/PF",
    );
    assert_eq!(
        p.packages[0].purl,
        "pkg:portage/dev-lang/python@3.11.6-r1?distro=gentoo"
    );
    assert_eq!(p.packages[0].licenses, ["PSF-2"]);
}

#[test]
fn other_managers() {
    let p = parse(&fixture("os_nix"), "nix/var/nix/db/db.sqlite");
    assert!(
        p.packages
            .iter()
            .any(|k| k.purl.starts_with("pkg:nix/glibc@2.38-27?hash="))
    );
    // The `-dev` output of openssl is kept apart from its default output.
    assert_eq!(purl_of(&p, "openssl").len(), 2);
    assert!(
        purl_of(&p, "openssl")
            .iter()
            .any(|s| s.contains("output=dev"))
    );
    assert_eq!(
        p.warnings.len(),
        1,
        "the version-less store path is counted"
    );

    let p = parse(&fixture("os_snap"), "snap/core22/1033/meta/snap.yaml");
    assert_eq!(p.packages[0].purl, "pkg:snap/core22@20231123?arch=amd64");
    let p = parse(
        &fixture("os_flatpak"),
        "var/lib/flatpak/app/org.gnome.Calculator/x86_64/stable/0123abcd/export/share/metainfo/org.gnome.Calculator.metainfo.xml",
    );
    assert_eq!(
        p.packages[0].purl,
        "pkg:flatpak/org.gnome.Calculator@45.0?arch=x86_64&branch=stable&commit=0123abcd"
    );
    let p = parse(
        &fixture("os_brew"),
        "opt/homebrew/Cellar/wget/1.21.4_1/INSTALL_RECEIPT.json",
    );
    assert_eq!(p.packages[0].purl, "pkg:brew/wget@1.21.4_1");
}

fn temp(name: &str) -> PathBuf {
    let p = std::env::temp_dir().join(format!("bellu-os-{}-{name}", std::process::id()));
    let _ = fs::remove_dir_all(&p);
    fs::create_dir_all(&p).unwrap();
    p
}

/// The distribution is read below the Target, never from the host.
#[cfg(unix)]
#[test]
fn os_release_comes_from_the_target() {
    let status = "Package: zlib1g\nStatus: install ok installed\nVersion: 1.2\n";
    // `etc/os-release` is an absolute symlink: inside an unpacked image it
    // names the image's file, on this host it would name the host's.
    let a = temp("abs");
    fs::create_dir_all(a.join("etc")).unwrap();
    fs::create_dir_all(a.join("var/lib/dpkg")).unwrap();
    fs::write(a.join("var/lib/dpkg/status"), status).unwrap();
    std::os::unix::fs::symlink("/etc/os-release", a.join("etc/os-release")).unwrap();
    let p = parse(&a, "var/lib/dpkg/status");
    assert!(
        !p.packages[0].purl.contains("distro"),
        "{}",
        p.packages[0].purl
    );
    assert_eq!(p.warnings.len(), 1);
    // With the `usr/lib/os-release` copy present, that one is used.
    fs::create_dir_all(a.join("usr/lib")).unwrap();
    fs::write(a.join("usr/lib/os-release"), "ID=debian\nVERSION_ID=11\n").unwrap();
    let p = parse(&a, "var/lib/dpkg/status");
    assert!(p.packages[0].purl.contains("distro=debian-11"));
    assert!(p.warnings.is_empty());
    // A relative symlink inside the Target is followed.
    fs::remove_file(a.join("etc/os-release")).unwrap();
    std::os::unix::fs::symlink("../usr/lib/os-release", a.join("etc/os-release")).unwrap();
    let p = parse(&a, "var/lib/dpkg/status");
    assert!(p.packages[0].purl.contains("distro=debian-11"));
    let _ = fs::remove_dir_all(&a);
}

#[test]
fn a_database_below_a_subdirectory_uses_that_subdirectorys_release() {
    let r = temp("sub");
    for (d, id) in [("one", "debian"), ("two", "ubuntu")] {
        fs::create_dir_all(r.join(d).join("etc")).unwrap();
        fs::create_dir_all(r.join(d).join("var/lib/dpkg")).unwrap();
        fs::write(
            r.join(d).join("etc/os-release"),
            format!("ID={id}\nVERSION_ID=\"1\"\n"),
        )
        .unwrap();
        fs::write(
            r.join(d).join("var/lib/dpkg/status"),
            "Package: aa\nStatus: install ok installed\nVersion: 1\n",
        )
        .unwrap();
    }
    let one = parse(&r, "one/var/lib/dpkg/status");
    let two = parse(&r, "two/var/lib/dpkg/status");
    assert!(one.packages[0].purl.contains("distro=debian-1"));
    assert!(two.packages[0].purl.contains("distro=ubuntu-1"));
    let all = catalog_root(&r.join("one"), 1 << 20);
    assert_eq!(all.len(), 1);
    assert_eq!(all[0].0, "var/lib/dpkg/status");
    assert_eq!(all[0].1.packages.len(), 1);
    let _ = fs::remove_dir_all(&r);
}

#[test]
fn catalog_root_finds_the_known_databases() {
    let r = temp("root");
    let copy = |from: &str, to: &str| {
        let t = r.join(to);
        fs::create_dir_all(t.parent().unwrap()).unwrap();
        fs::copy(fixture(from).join(to), t).unwrap();
    };
    copy("os_apk", "lib/apk/db/installed");
    copy("os_apk", "etc/os-release");
    copy("os_pacman", "var/lib/pacman/local/openssl-3.1.4-1/desc");
    copy("os_portage", "var/db/pkg/dev-lang/python-3.11.6-r1/PF");
    copy("os_rpm_ndb", "var/lib/rpm/Packages.db");
    let found = catalog_root(&r, 1 << 20);
    let mut names: Vec<&str> = found.iter().map(|(p, _)| p.as_str()).collect();
    names.sort_unstable();
    assert_eq!(
        names,
        [
            "lib/apk/db/installed",
            "var/db/pkg/dev-lang/python-3.11.6-r1/PF",
            "var/lib/pacman/local/openssl-3.1.4-1/desc",
            "var/lib/rpm/Packages.db",
        ]
    );
    // The size limit applies to every read.
    assert!(catalog_root(&r, 10).is_empty());
    let _ = fs::remove_dir_all(&r);
}

#[test]
fn hostile_and_damaged_databases_do_not_crash() {
    let root = fixture("os_rpm_sqlite");
    let rel = "usr/lib/sysimage/rpm/rpmdb.sqlite";
    let good = fs::read(root.join(rel)).unwrap();
    let ctx = ParseCtx {
        path: rel,
        root: Some(&root),
        max_file_size: 1 << 20,
    };
    // Every prefix and a page-sized zeroed hole parse without a panic.
    for cut in (0..good.len()).step_by(257) {
        let _ = parse_file(Format::RpmSqlite, &good[..cut], &ctx);
    }
    let mut holed = good.clone();
    holed[4096..8192].fill(0);
    let p = parse_file(Format::RpmSqlite, &holed, &ctx);
    assert!(p.error.is_some() || p.packages.len() <= 3);
    // A b-tree whose child pointer loops back to the root page.
    let mut loopy = good.clone();
    loopy[100] = 5; // page 1 becomes an interior table page
    loopy[103..105].copy_from_slice(&0u16.to_be_bytes());
    loopy[108..112].copy_from_slice(&1u32.to_be_bytes());
    let p = parse_file(Format::RpmSqlite, &loopy, &ctx);
    assert!(p.error.is_some());
    // Wrong content for each format: an error, never a panic.
    for f in [
        Format::RpmSqlite,
        Format::RpmBdb,
        Format::RpmNdb,
        Format::NixDb,
        Format::WingetDb,
    ] {
        for junk in [&b"garbage"[..], &[0u8; 8192][..], &[0xff; 8192][..]] {
            let p = parse_file(f, junk, &ctx);
            assert!(p.packages.is_empty());
        }
    }
    // A Berkeley DB and an NDB file cut at every page boundary.
    for (rel, f) in [
        ("var/lib/rpm/Packages", Format::RpmBdb),
        ("var/lib/rpm/Packages.db", Format::RpmNdb),
    ] {
        let dir = fixture(if f == Format::RpmBdb {
            "os_rpm_bdb"
        } else {
            "os_rpm_ndb"
        });
        let bytes = fs::read(dir.join(rel)).unwrap();
        let full = parse_file(f, &bytes, &ctx).packages.len();
        assert_eq!(full, 4);
        for cut in (0..bytes.len()).step_by(61) {
            let part = parse_file(f, &bytes[..cut], &ctx);
            assert!(part.packages.len() <= full);
        }
    }
}

#[test]
fn a_wal_next_to_a_database_is_reported() {
    let r = temp("wal");
    let rel = "usr/lib/sysimage/rpm/rpmdb.sqlite";
    let dir = r.join("usr/lib/sysimage/rpm");
    fs::create_dir_all(&dir).unwrap();
    let mut db = fs::read(fixture("os_rpm_sqlite").join(rel)).unwrap();
    // Header bytes 18 and 19 are 2 for a database in WAL mode.
    db[18] = 2;
    db[19] = 2;
    fs::write(r.join(rel), &db).unwrap();
    let ctx = ParseCtx {
        path: rel,
        root: Some(&r),
        max_file_size: 1 << 20,
    };
    assert!(
        !parse_file(Format::RpmSqlite, &db, &ctx)
            .warnings
            .iter()
            .any(|w| w.contains("write-ahead"))
    );
    fs::write(r.join(format!("{rel}-wal")), b"x").unwrap();
    assert!(
        parse_file(Format::RpmSqlite, &db, &ctx)
            .warnings
            .iter()
            .any(|w| w.contains("write-ahead"))
    );
    let _ = fs::remove_dir_all(&r);
}
