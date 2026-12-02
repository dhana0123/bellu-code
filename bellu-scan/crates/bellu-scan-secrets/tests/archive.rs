//! Requirement 8.14: secrets inside zip, tar and gzip files (3 nested
//! levels) and inside binary files, with bounded, in-memory extraction.
//! Archives are built here byte by byte; nothing touches the disk.
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::RelPath;
use bellu_scan_rules::RulePack;
use bellu_scan_secrets::SecretsEngine;
use bellu_scan_secrets::archive::{ArchiveLimits, ArchiveState, safe_entry_name, sniff, walk};
use bellu_scan_walker::{FileInput, FileMeta, is_binary};
use miniz_oxide::deflate::compress_to_vec;
use proptest::prelude::*;

const SECRET: &str = "ghp_38aIBnYYURLgfB0eKJkwreHBIgJLVHKtP3sk";

fn secret_text() -> Vec<u8> {
    format!("API_KEY=\"{SECRET}\"\n").into_bytes()
}

fn zip(entries: &[(&str, &[u8], bool)]) -> Vec<u8> {
    let mut out = Vec::new();
    let mut cd = Vec::new();
    for (name, data, deflate) in entries {
        let body = if *deflate {
            compress_to_vec(data, 6)
        } else {
            data.to_vec()
        };
        let off = out.len() as u32;
        let method: u16 = if *deflate { 8 } else { 0 };
        out.extend(b"PK\x03\x04");
        out.extend([20, 0, 0, 0]);
        out.extend(method.to_le_bytes());
        out.extend([0u8; 4]); // time, date
        out.extend([0u8; 4]); // crc (not checked)
        out.extend((body.len() as u32).to_le_bytes());
        out.extend((data.len() as u32).to_le_bytes());
        out.extend((name.len() as u16).to_le_bytes());
        out.extend([0, 0]);
        out.extend(name.as_bytes());
        out.extend(&body);
        cd.extend(b"PK\x01\x02");
        cd.extend([20, 0, 20, 0, 0, 0]);
        cd.extend(method.to_le_bytes());
        cd.extend([0u8; 8]);
        cd.extend((body.len() as u32).to_le_bytes());
        cd.extend((data.len() as u32).to_le_bytes());
        cd.extend((name.len() as u16).to_le_bytes());
        cd.extend([0u8; 12]);
        cd.extend(off.to_le_bytes());
        cd.extend(name.as_bytes());
    }
    let cd_off = out.len() as u32;
    let cd_len = cd.len() as u32;
    out.extend(cd);
    out.extend(b"PK\x05\x06\0\0\0\0");
    out.extend((entries.len() as u16).to_le_bytes());
    out.extend((entries.len() as u16).to_le_bytes());
    out.extend(cd_len.to_le_bytes());
    out.extend(cd_off.to_le_bytes());
    out.extend([0, 0]);
    out
}

fn tar(entries: &[(&str, &[u8])]) -> Vec<u8> {
    let mut out = Vec::new();
    for (name, data) in entries {
        let mut h = [0u8; 512];
        h[..name.len()].copy_from_slice(name.as_bytes());
        h[100..107].copy_from_slice(b"0000644");
        h[124..135].copy_from_slice(format!("{:011o}", data.len()).as_bytes());
        h[156] = b'0';
        h[257..262].copy_from_slice(b"ustar");
        out.extend(h);
        out.extend(*data);
        out.extend(vec![0u8; (512 - data.len() % 512) % 512]);
    }
    out.extend([0u8; 1024]);
    out
}

fn gzip(data: &[u8]) -> Vec<u8> {
    let mut out = vec![0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 3];
    out.extend(compress_to_vec(data, 6));
    out.extend([0u8; 8]);
    out
}

fn context() -> ScanContext {
    let pack = RulePack::builtin().unwrap();
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: PathBuf::from("."),
    }
}

fn scan(path: &str, bytes: &[u8]) -> BufferSink {
    let ctx = context();
    let engine = SecretsEngine::new();
    engine.prepare(&ctx).unwrap();
    let f = FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: bytes.len() as u64,
            binary: is_binary(bytes),
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(bytes),
    };
    let mut sink = BufferSink::default();
    engine
        .scan_file(&ctx, &f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

fn files(sink: &BufferSink) -> Vec<String> {
    sink.findings
        .iter()
        .map(|f| f.finding.file().as_str().to_owned())
        .collect()
}

fn codes(sink: &BufferSink) -> Vec<&str> {
    sink.warnings.iter().map(|w| w.code.as_str()).collect()
}

#[test]
fn finds_secret_in_stored_and_deflated_zip_entries() {
    let s = secret_text();
    let z = zip(&[("a/stored.env", &s, false), ("deflated.env", &s, true)]);
    let sink = scan("pkg.zip", &z);
    let f = files(&sink);
    assert!(f.contains(&"pkg.zip!/a/stored.env".to_owned()), "{f:?}");
    assert!(f.contains(&"pkg.zip!/deflated.env".to_owned()), "{f:?}");
    let json = serde_json::to_string(&sink.findings[0].finding).unwrap();
    assert!(!json.contains(SECRET));
}

#[test]
fn finds_secret_in_tar_gzip_and_tgz() {
    let s = secret_text();
    let t = tar(&[("conf/.env", &s)]);
    assert!(files(&scan("a.tar", &t)).contains(&"a.tar!/conf/.env".to_owned()));
    let g = gzip(&s);
    assert!(files(&scan("log.txt.gz", &g)).contains(&"log.txt.gz!/log.txt".to_owned()));
    let tgz = gzip(&t);
    assert!(files(&scan("rel.tgz", &tgz)).contains(&"rel.tgz!/rel!/conf/.env".to_owned()));
}

#[test]
fn opens_three_levels_and_stops_at_the_fourth() {
    let s = secret_text();
    let l3 = zip(&[("deep.env", &s, true)]);
    let l2 = zip(&[("l3.zip", &l3, true)]);
    let l1 = zip(&[("l2.zip", &l2, true)]);
    // outer (1) > l2 (2) > l3 (3): opened.
    let sink = scan("outer.zip", &l1);
    assert!(
        files(&sink).contains(&"outer.zip!/l2.zip!/l3.zip!/deep.env".to_owned()),
        "{:?} {:?}",
        files(&sink),
        codes(&sink)
    );
    // One more wrapper puts the secret at level 4: not opened, warned.
    let l0 = zip(&[("l1.zip", &l1, true)]);
    let sink = scan("outer.zip", &l0);
    assert!(sink.findings.is_empty());
    assert_eq!(codes(&sink), ["archive_limit_reached"]);
}

#[test]
fn zip_bomb_is_cut_by_entry_and_total_limits() {
    let small = ArchiveLimits {
        max_depth: 3,
        max_entries: 100,
        max_total: 1024 * 1024,
        max_entry: 256 * 1024,
    };
    let run = |z: &[u8]| {
        let mut seen = Vec::new();
        let mut st = ArchiveState::default();
        walk(
            sniff(z).unwrap(),
            z,
            "b.zip",
            1,
            &small,
            &mut st,
            &mut |l, _| seen.push(l.to_owned()),
        );
        (seen, st.notes.iter().map(|n| n.code).collect::<Vec<_>>())
    };
    // 4 MiB of zeros deflates to a few KiB but passes the entry limit; the
    // entry after it is still read.
    let bomb = vec![0u8; 4 * 1024 * 1024];
    let z = zip(&[("bomb.bin", &bomb, true), ("ok.env", &secret_text(), true)]);
    assert!(z.len() < 10_000);
    let (seen, codes) = run(&z);
    assert_eq!(seen, ["b.zip!/ok.env"]);
    assert_eq!(codes, ["archive_limit_reached"]);
    // Entries that each fit but together pass the total limit.
    let big = vec![b'a'; 200 * 1024];
    let named: Vec<String> = (0..8).map(|i| format!("f{i}.txt")).collect();
    let entries: Vec<(&str, &[u8], bool)> =
        named.iter().map(|n| (n.as_str(), &big[..], true)).collect();
    let (seen, codes) = run(&zip(&entries));
    assert_eq!(seen.len(), 5);
    assert_eq!(codes, ["archive_limit_reached"]);
}

#[test]
fn entry_count_is_limited() {
    let names: Vec<String> = (0..1_100).map(|i| format!("e{i}.txt")).collect();
    let entries: Vec<(&str, &[u8], bool)> = names
        .iter()
        .map(|n| (n.as_str(), &b"x"[..], false))
        .collect();
    let sink = scan("many.zip", &zip(&entries));
    assert_eq!(codes(&sink), ["archive_limit_reached"]);
}

#[test]
fn traversal_names_are_skipped_with_a_warning() {
    let s = secret_text();
    let z = zip(&[
        ("../../evil.env", &s, false),
        ("/abs.env", &s, false),
        ("ok/x.env", &s, false),
    ]);
    let sink = scan("t.zip", &z);
    assert_eq!(files(&sink), ["t.zip!/ok/x.env"]);
    assert_eq!(codes(&sink), ["archive_unsafe_path", "archive_unsafe_path"]);
    let t = tar(&[("a/../../evil.env", &s)]);
    let sink = scan("t.tar", &t);
    assert!(sink.findings.is_empty());
    assert_eq!(codes(&sink), ["archive_unsafe_path"]);
}

#[test]
fn damaged_archives_warn_and_do_not_panic() {
    let s = secret_text();
    let mut z = zip(&[("a.env", &s, true)]);
    z.truncate(z.len() - 10);
    let sink = scan("bad.zip", &z);
    assert_eq!(codes(&sink), ["archive_unreadable"]);
    let sink = scan(
        "bad.gz",
        &[
            0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 3, 0xff, 0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9,
        ],
    );
    assert_eq!(codes(&sink), ["archive_unreadable"]);
    let mut t = tar(&[("a.env", &s)]);
    t.truncate(520);
    let sink = scan("bad.tar", &t);
    assert_eq!(codes(&sink), ["archive_unreadable"]);
}

#[test]
fn encrypted_zip_entry_is_skipped() {
    let s = secret_text();
    let mut z = zip(&[("a.env", &s, false)]);
    // Set the encryption bit in the central directory entry.
    let cd = z.windows(4).position(|w| w == b"PK\x01\x02").unwrap();
    z[cd + 8] |= 1;
    let sink = scan("enc.zip", &z);
    assert!(sink.findings.is_empty());
    assert_eq!(codes(&sink), ["archive_unreadable"]);
}

#[test]
fn binary_file_strings_are_scanned() {
    let mut b = vec![0u8, 1, 2, 0xff, 0xfe, 0];
    b.extend(secret_text());
    b.extend([0, 0, 7, 9]);
    let sink = scan("tool.bin", &b);
    assert_eq!(files(&sink), ["tool.bin"]);
    // Plain binary without a secret stays quiet.
    assert!(scan("clean.bin", &[0u8, 1, 2, 3, 0xff]).findings.is_empty());
}

#[test]
fn text_files_are_unchanged() {
    let sink = scan("a.env", &secret_text());
    assert_eq!(files(&sink), ["a.env"]);
    assert!(sink.warnings.is_empty());
}

#[test]
fn walk_reports_only_leaf_entries() {
    let s = secret_text();
    let inner = zip(&[("x.txt", &s, false)]);
    let outer = tar(&[("in.zip", &inner), ("y.txt", b"plain")]);
    let mut seen = Vec::new();
    let mut st = ArchiveState::default();
    walk(
        sniff(&outer).unwrap(),
        &outer,
        "o.tar",
        1,
        &ArchiveLimits::default(),
        &mut st,
        &mut |l, _| seen.push(l.to_owned()),
    );
    assert_eq!(seen, ["o.tar!/in.zip!/x.txt", "o.tar!/y.txt"]);
}

proptest! {
    /// Every accepted entry name is relative, has no `.`/`..` segments and
    /// parses as a RelPath, whatever the input.
    #[test]
    fn accepted_names_are_always_safe(raw in "[a-zA-Z0-9./\\\\:_ -]{0,40}") {
        if let Some(n) = safe_entry_name(&raw) {
            prop_assert!(RelPath::parse(&n).is_ok(), "{n:?}");
            prop_assert!(!n.split('/').any(|s| s == ".." || s == "." || s.is_empty()));
            prop_assert!(!n.contains('\\') || raw.contains('\\'));
        }
    }

    /// Random bytes behind a valid magic never panic and never exceed limits.
    #[test]
    fn garbage_after_magic_never_panics(tail in proptest::collection::vec(any::<u8>(), 0..2048), kind in 0u8..3) {
        let mut data = match kind {
            0 => b"PK\x03\x04".to_vec(),
            1 => vec![0x1f, 0x8b, 8, 0],
            _ => vec![0u8; 257].into_iter().chain(*b"ustar").collect(),
        };
        data.extend(tail);
        let mut st = ArchiveState::default();
        let mut n = 0usize;
        if let Some(k) = sniff(&data) {
            walk(k, &data, "g", 1, &ArchiveLimits::default(), &mut st, &mut |_, _| n += 1);
        }
        prop_assert!(n <= ArchiveLimits::default().max_entries);
    }
}
