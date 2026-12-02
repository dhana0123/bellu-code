//! Unpacking tests on archives built in memory. Every test takes `LOCK`
//! because some of them look for scratch directories that were left behind.

use std::fs;
use std::os::unix::fs::{MetadataExt, symlink};
use std::path::{Path, PathBuf};
use std::sync::Mutex;

use serde_json::json;
use sha2::{Digest as _, Sha256};

use super::gzip::tests::gz;
use super::tar::build::{dir, entry, file, finish, symlink as tar_symlink, with_mode};
use super::*;

static LOCK: Mutex<()> = Mutex::new(());

fn sha(data: &[u8]) -> String {
    hex(&Sha256::digest(data))
}

struct Tmp(PathBuf);

impl Tmp {
    fn new(name: &str) -> Tmp {
        let p = std::env::temp_dir().join(format!("bellu-img-test-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        Tmp(p)
    }
    fn write(&self, name: &str, bytes: &[u8]) -> PathBuf {
        let p = self.0.join(name);
        fs::write(&p, bytes).unwrap();
        p
    }
}

impl Drop for Tmp {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn leftovers() -> Vec<String> {
    let prefix = format!("bellu-scan-image-{}-", std::process::id());
    fs::read_dir(std::env::temp_dir())
        .unwrap()
        .filter_map(|e| e.ok()?.file_name().into_string().ok())
        .filter(|n| n.starts_with(&prefix))
        .collect()
}

/// A layer: the tar bytes as stored and the tar bytes uncompressed.
struct Layer {
    stored: Vec<u8>,
    plain: Vec<u8>,
}

fn plain(parts: Vec<Vec<u8>>) -> Layer {
    let t = finish(parts);
    Layer {
        stored: t.clone(),
        plain: t,
    }
}

fn gzipped(parts: Vec<Vec<u8>>) -> Layer {
    let t = finish(parts);
    Layer {
        stored: gz(&t),
        plain: t,
    }
}

fn docker_save(layers: &[Layer], diff_ids: bool) -> Vec<u8> {
    let mut parts = Vec::new();
    let mut names = Vec::new();
    for (i, l) in layers.iter().enumerate() {
        let n = format!("l{i}/layer.tar");
        parts.push(file(&n, &l.stored));
        names.push(n);
    }
    let diff: Vec<String> = layers
        .iter()
        .map(|l| format!("sha256:{}", sha(&l.plain)))
        .collect();
    let cfg = if diff_ids {
        json!({"rootfs": {"type": "layers", "diff_ids": diff}, "history": layers.iter().map(|_| json!({"created_by": "RUN x"})).collect::<Vec<_>>()})
    } else {
        json!({})
    };
    parts.push(file("config.json", cfg.to_string().as_bytes()));
    let m = json!([{"Config": "config.json", "RepoTags": ["demo:1"], "Layers": names}]);
    parts.push(file("manifest.json", m.to_string().as_bytes()));
    finish(parts)
}

fn oci_layout(layers: &[Layer]) -> Vec<u8> {
    let mut parts = vec![file("oci-layout", br#"{"imageLayoutVersion":"1.0.0"}"#)];
    let mut descs = Vec::new();
    for l in layers {
        let d = sha(&l.stored);
        parts.push(file(&format!("blobs/sha256/{d}"), &l.stored));
        descs.push(json!({"mediaType": "application/vnd.oci.image.layer.v1.tar", "digest": format!("sha256:{d}"), "size": l.stored.len()}));
    }
    let diff: Vec<String> = layers
        .iter()
        .map(|l| format!("sha256:{}", sha(&l.plain)))
        .collect();
    let cfg = json!({"rootfs": {"type": "layers", "diff_ids": diff}}).to_string();
    let cd = sha(cfg.as_bytes());
    parts.push(file(&format!("blobs/sha256/{cd}"), cfg.as_bytes()));
    let man = json!({"schemaVersion": 2, "config": {"digest": format!("sha256:{cd}"), "size": cfg.len()}, "layers": descs}).to_string();
    let md = sha(man.as_bytes());
    parts.push(file(&format!("blobs/sha256/{md}"), man.as_bytes()));
    let idx = json!({"schemaVersion": 2, "manifests": [{"digest": format!("sha256:{md}"), "size": man.len(), "annotations": {"org.opencontainers.image.ref.name": "demo:oci"}}]});
    parts.push(file("index.json", idx.to_string().as_bytes()));
    finish(parts)
}

fn read(root: &Path, rel: &str) -> String {
    fs::read_to_string(root.join(rel)).unwrap()
}

fn exists(root: &Path, rel: &str) -> bool {
    fs::symlink_metadata(root.join(rel)).is_ok()
}

fn limits() -> ImageLimits {
    ImageLimits::default()
}

#[test]
fn docker_save_layers_merge_in_order_with_whiteouts() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("docker");
    let base = gzipped(vec![
        dir("etc/"),
        file("etc/os-release", b"ID=debian\nVERSION_ID=\"12\"\n"),
        file("etc/old.conf", b"old"),
        dir("var/"),
        dir("var/cache/"),
        file("var/cache/a", b"a"),
        file("var/cache/b", b"b"),
        dir("opt/"),
        file("opt/lower", b"l"),
        file("gone", b"x"),
    ]);
    let top = plain(vec![
        file("etc/.wh.old.conf", b""),
        file("etc/new.conf", b"new"),
        file("var/cache/.wh..wh..opq", b""),
        file("var/cache/c", b"c"),
        file(".wh.gone", b""),
        file("opt/upper", b"u"),
        file("gone", b"back"),
    ]);
    let tarball = t.write("img.tar", &docker_save(&[base, top], true));
    let u = unpack_image(&tarball, &limits()).unwrap();
    let r = u.root();
    assert_eq!(u.name(), "demo:1");
    assert_eq!(u.layers().len(), 2);
    assert_eq!(read(r, "etc/os-release"), "ID=debian\nVERSION_ID=\"12\"\n");
    assert!(
        !exists(r, "etc/old.conf"),
        "whiteout removes the lower file"
    );
    assert_eq!(read(r, "etc/new.conf"), "new");
    assert!(
        !exists(r, "var/cache/a") && !exists(r, "var/cache/b"),
        "opaque dir hides the lower files"
    );
    assert_eq!(read(r, "var/cache/c"), "c");
    assert_eq!(read(r, "opt/lower"), "l");
    assert_eq!(read(r, "opt/upper"), "u");
    // `gone` is whited out and written again by the same layer: the new file stays.
    assert_eq!(read(r, "gone"), "back");
    assert!(has_os_release(r));
    // Layer attribution and the digest of the uncompressed tar.
    assert_eq!(
        u.layer_of("etc/os-release").unwrap().digest,
        u.layers()[0].digest
    );
    assert_eq!(
        u.layer_of("etc/new.conf").unwrap().digest,
        u.layers()[1].digest
    );
    assert!(u.layers()[0].digest.starts_with("sha256:"));
    assert_eq!(u.layers()[0].created_by.as_deref(), Some("RUN x"));
    let scratch = r.parent().unwrap().to_path_buf();
    drop(u);
    assert!(
        !scratch.exists(),
        "the scratch directory is removed on drop"
    );
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn oci_layout_is_read_and_digests_are_checked() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("oci");
    let l = gzipped(vec![dir("srv/"), file("srv/app", b"hello")]);
    let bytes = oci_layout(&[l]);
    let tarball = t.write("oci.tar", &bytes);
    let u = unpack_image(&tarball, &limits()).unwrap();
    assert_eq!(u.name(), "demo:oci");
    assert_eq!(read(u.root(), "srv/app"), "hello");
    drop(u);
    // A gzip-compressed archive works too.
    let gzfile = t.write("oci.tar.gz", &gz(&bytes));
    let u = unpack_image(&gzfile, &limits()).unwrap();
    assert_eq!(read(u.root(), "srv/app"), "hello");
    drop(u);
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn a_changed_layer_byte_is_a_corrupt_layer_naming_its_digest() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("corrupt-digest");
    // Same size, different content: the tar stays valid, the digest does not.
    let good = plain(vec![file("a", b"AAAA")]);
    let diff = format!("sha256:{}", sha(&good.plain));
    let mut evil = good.stored.clone();
    let at = evil.windows(4).position(|w| w == b"AAAA").unwrap();
    evil[at] = b'B';
    let tarball = t.write(
        "img.tar",
        &docker_save(
            &[Layer {
                stored: evil,
                plain: good.plain,
            }],
            true,
        ),
    );
    let e = unpack_image(&tarball, &limits()).unwrap_err();
    assert!(
        matches!(e, ImageError::Corrupt { layer: Some(ref l), .. } if *l == diff),
        "{e}"
    );
    assert_eq!(e.exit_code(), ExitCode::Usage);
    assert!(e.to_string().contains(&diff));
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn truncated_or_damaged_layers_are_corrupt() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("corrupt-layer");
    let l = gzipped(vec![file("a", &[1u8; 5000]), file("b", b"x")]);
    let diff = format!("sha256:{}", sha(&l.plain));
    // Cut gzip data.
    let cut = Layer {
        stored: l.stored[..l.stored.len() - 12].to_vec(),
        plain: l.plain.clone(),
    };
    let e = unpack_image(&t.write("cut.tar", &docker_save(&[cut], true)), &limits()).unwrap_err();
    assert!(
        matches!(&e, ImageError::Corrupt { layer: Some(x), .. } if *x == diff),
        "{e}"
    );
    // A flipped byte inside the deflate stream.
    let mut flipped = l.stored.clone();
    let mid = flipped.len() / 2;
    flipped[mid] ^= 0xff;
    let e = unpack_image(
        &t.write(
            "flip.tar",
            &docker_save(
                &[Layer {
                    stored: flipped,
                    plain: l.plain.clone(),
                }],
                true,
            ),
        ),
        &limits(),
    )
    .unwrap_err();
    assert!(
        matches!(&e, ImageError::Corrupt { layer: Some(x), .. } if *x == diff),
        "{e}"
    );
    // An uncompressed layer that is cut inside an entry, without diff IDs.
    let p = plain(vec![file("a", &[1u8; 5000])]);
    let cut = Layer {
        stored: p.stored[..3000].to_vec(),
        plain: p.plain,
    };
    let e = unpack_image(&t.write("cut2.tar", &docker_save(&[cut], false)), &limits()).unwrap_err();
    assert!(
        matches!(&e, ImageError::Corrupt { layer: Some(x), .. } if x == "l0/layer.tar"),
        "{e}"
    );
    // The layer file is missing from the archive.
    let mut parts = vec![file(
        "manifest.json",
        br#"[{"Config":"c.json","Layers":["nope/layer.tar"]}]"#,
    )];
    parts.push(file("c.json", b"{}"));
    let e = unpack_image(&t.write("miss.tar", &finish(parts)), &limits()).unwrap_err();
    assert!(matches!(e, ImageError::Corrupt { .. }), "{e}");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn files_that_are_not_images_are_reported_as_such() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("not-image");
    for (name, bytes) in [
        ("a.txt", b"just some text".to_vec()),
        ("empty", Vec::new()),
        ("plain.tar", finish(vec![file("readme", b"hi")])),
        ("plain.tgz", gz(&finish(vec![file("readme", b"hi")]))),
        ("text.gz", gz(b"log line\nlog line\n")),
    ] {
        let e = unpack_image(&t.write(name, &bytes), &limits()).unwrap_err();
        assert!(matches!(e, ImageError::NotAnImage), "{name}: {e}");
    }
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn hostile_entries_never_leave_the_root() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("hostile");
    let canary = t.0.join("canary");
    fs::create_dir_all(&canary).unwrap();
    fs::write(canary.join("secret"), "host data").unwrap();
    let l = plain(vec![
        file("../escape", b"x"),
        file("a/../../escape2", b"x"),
        file("/abs-file", b"x"),
        entry("link-abs-file", b'1', b"", "/etc/passwd"),
        tar_symlink("up", &[".."; 6].join("/")),
        tar_symlink("up2", "../outside"),
        dir("etc/"),
        tar_symlink("rootlink", "/"),
        tar_symlink("hostetc", "/etc"),
        file("hostetc/planted", b"inside"),
        tar_symlink("deep/loop", "loop"),
        entry("dev-null", b'3', b"", ""),
        entry("blk", b'4', b"", ""),
        entry("fifo", b'6', b"", ""),
        with_mode(file("suid", b"#!/bin/sh\n"), "0004755"),
        with_mode(dir("sticky/"), "0001777"),
    ]);
    let tarball = t.write("img.tar", &docker_save(&[l], true));
    let u = unpack_image(&tarball, &limits()).unwrap();
    let r = u.root();
    let scratch = r.parent().unwrap().to_path_buf();
    // Nothing was written next to the root or at a parent path.
    assert!(!scratch.join("escape").exists());
    assert!(!t.0.join("escape").exists() && !t.0.join("escape2").exists());
    assert!(!exists(r, "abs-file") && !exists(r, "link-abs-file"));
    assert!(
        !exists(r, "up") && !exists(r, "up2"),
        "links that leave the root are not created"
    );
    // An absolute link names the image root, never the host.
    assert_eq!(fs::read_link(r.join("hostetc")).unwrap(), Path::new("etc"));
    assert_eq!(read(r, "etc/planted"), "inside");
    assert!(!Path::new("/etc/planted").exists());
    assert_eq!(fs::read_link(r.join("rootlink")).unwrap(), Path::new("."));
    // Special files are not created.
    assert!(!exists(r, "dev-null") && !exists(r, "blk") && !exists(r, "fifo"));
    // No mode bit of the image survives.
    let m = fs::metadata(r.join("suid")).unwrap().mode();
    assert_eq!(m & 0o7777, 0o644);
    assert_eq!(
        fs::metadata(r.join("sticky")).unwrap().mode() & 0o7777,
        0o755
    );
    // The canary was not touched.
    assert_eq!(
        fs::read_to_string(canary.join("secret")).unwrap(),
        "host data"
    );
    let w: Vec<&str> = u.warnings().iter().map(|w| w.message.as_str()).collect();
    assert!(w.iter().any(|m| m.contains("`..`")), "{w:?}");
    assert!(w.iter().any(|m| m.contains("absolute")), "{w:?}");
    assert!(w.iter().any(|m| m.contains("special entries")), "{w:?}");
}

#[test]
fn a_link_through_a_link_cannot_be_used_to_write_outside() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("chain");
    let outside = t.0.join("outside");
    fs::create_dir_all(&outside).unwrap();
    // `a -> b`, `b -> ../x` (refused), then a write through `a/`.
    let l = plain(vec![
        tar_symlink("a", "b"),
        tar_symlink("b", "../x"),
        file("a/payload", b"p"),
        tar_symlink("c", "d"),
        tar_symlink("d", "c"),
        file("c/payload", b"p"),
    ]);
    let u = unpack_image(&t.write("img.tar", &docker_save(&[l], false)), &limits()).unwrap();
    // The refused link `b` leaves `a` dangling; the write through it creates
    // the directory `b` inside the root, as a runtime would.
    assert_eq!(read(u.root(), "b/payload"), "p");
    assert!(fs::symlink_metadata(u.root().join("b")).unwrap().is_dir());
    assert!(!exists(u.root(), "payload"));
    assert!(fs::read_dir(&outside).unwrap().next().is_none());
    assert!(!u.root().parent().unwrap().join("payload").exists());
    assert!(!t.0.join("x").exists());
}

#[test]
fn hard_links_and_layer_replacement() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("hard");
    let l0 = plain(vec![
        dir("bin/"),
        file("bin/real", b"content"),
        entry("bin/alias", b'1', b"", "bin/real"),
        dir("data/"),
        file("data/f", b"x"),
        tar_symlink("lib", "usr/lib"),
        dir("usr/"),
        dir("usr/lib/"),
    ]);
    // A file replaces a directory; a directory replaces a file; a write
    // through the merged-usr style link lands in the real directory.
    let l1 = plain(vec![
        file("data", b"now a file"),
        dir("bin/real/"),
        file("lib/libc.so", b"so"),
    ]);
    let u = unpack_image(
        &t.write("img.tar", &docker_save(&[l0, l1], true)),
        &limits(),
    )
    .unwrap();
    let r = u.root();
    assert_eq!(read(r, "data"), "now a file");
    assert!(r.join("bin/real").is_dir());
    assert_eq!(read(r, "bin/alias"), "content");
    assert_eq!(read(r, "usr/lib/libc.so"), "so");
    assert!(
        fs::symlink_metadata(r.join("lib"))
            .unwrap()
            .file_type()
            .is_symlink()
    );
    assert_eq!(
        u.layer_of("usr/lib/libc.so").unwrap().digest,
        u.layers()[1].digest
    );
}

#[test]
fn bounds_stop_the_unpack() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("limits");
    let big = gzipped(vec![file("zeros", &vec![0u8; 200_000])]);
    let tarball = t.write("big.tar", &docker_save(&[big], true));
    let small = ImageLimits {
        max_total_bytes: 50_000,
        ..limits()
    };
    let e = unpack_image(&tarball, &small).unwrap_err();
    assert!(matches!(e, ImageError::Limit(_)), "{e}");
    assert_eq!(e.exit_code(), ExitCode::Usage);

    let many = plain((0..20).map(|i| file(&format!("f{i}"), b"x")).collect());
    let tarball = t.write("many.tar", &docker_save(&[many], true));
    let e = unpack_image(
        &tarball,
        &ImageLimits {
            max_entries: 10,
            ..limits()
        },
    )
    .unwrap_err();
    assert!(matches!(e, ImageError::Limit(_)), "{e}");

    let deep = plain(vec![
        file(&format!("{}f", "d/".repeat(40)), b"x"),
        file("ok", b"y"),
    ]);
    let tarball = t.write("deep.tar", &docker_save(&[deep], true));
    let u = unpack_image(
        &tarball,
        &ImageLimits {
            max_depth: 10,
            ..limits()
        },
    )
    .unwrap();
    assert!(exists(u.root(), "ok") && !exists(u.root(), "d"));
    assert!(
        u.warnings()
            .iter()
            .any(|w| w.message.contains("deeper than 10"))
    );
    drop(u);

    let layers: Vec<Layer> = (0..3)
        .map(|i| plain(vec![file(&format!("f{i}"), b"x")]))
        .collect();
    let tarball = t.write("layers.tar", &docker_save(&layers, true));
    let e = unpack_image(
        &tarball,
        &ImageLimits {
            max_layers: 2,
            ..limits()
        },
    )
    .unwrap_err();
    assert!(matches!(e, ImageError::Limit(_)), "{e}");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn zstd_layers_are_unsupported_not_corrupt() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("zstd");
    let z = Layer {
        stored: vec![0x28, 0xb5, 0x2f, 0xfd, 1, 2, 3, 4],
        plain: Vec::new(),
    };
    let e = unpack_image(&t.write("z.tar", &docker_save(&[z], false)), &limits()).unwrap_err();
    assert!(matches!(e, ImageError::Unsupported { .. }), "{e}");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn os_release_lookup_stays_inside_the_root() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let t = Tmp::new("osrel");
    assert!(!has_os_release(&t.0));
    fs::create_dir_all(t.0.join("etc")).unwrap();
    // A link to the host's file does not count.
    symlink("/etc/os-release", t.0.join("etc/os-release")).unwrap();
    assert!(!has_os_release(&t.0));
    fs::create_dir_all(t.0.join("usr/lib")).unwrap();
    fs::write(t.0.join("usr/lib/os-release"), "ID=alpine\n").unwrap();
    assert!(has_os_release(&t.0));
}

mod props {
    use super::*;
    use proptest::prelude::*;

    fn comp() -> impl Strategy<Value = &'static str> {
        prop::sample::select(vec![
            "a",
            "b",
            "etc",
            "..",
            ".",
            "",
            ".wh.a",
            ".wh..wh..opq",
            ".wh.etc",
            "x y",
        ])
    }

    fn path() -> impl Strategy<Value = String> {
        (any::<bool>(), prop::collection::vec(comp(), 1..5))
            .prop_map(|(abs, c)| format!("{}{}", if abs { "/" } else { "" }, c.join("/")))
    }

    #[derive(Debug, Clone)]
    enum Op {
        File(String),
        Dir(String),
        Symlink(String, String),
        Hardlink(String, String),
        Device(String),
    }

    fn op() -> impl Strategy<Value = Op> {
        prop_oneof![
            path().prop_map(Op::File),
            path().prop_map(Op::Dir),
            (path(), path()).prop_map(|(a, b)| Op::Symlink(a, b)),
            (path(), path()).prop_map(|(a, b)| Op::Hardlink(a, b)),
            path().prop_map(Op::Device),
        ]
    }

    fn every_path(root: &Path, out: &mut Vec<PathBuf>) {
        for e in fs::read_dir(root).unwrap() {
            let p = e.unwrap().path();
            let is_dir = fs::symlink_metadata(&p).unwrap().is_dir();
            out.push(p.clone());
            if is_dir {
                every_path(&p, out);
            }
        }
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(48))]

        /// Whatever the entries say, the unpacked tree stays inside the
        /// scratch root: nothing is created next to it, every link resolves
        /// inside it or dangles, no special file or mode bit appears, and the
        /// scratch directory is gone afterwards.
        ///
        /// **Validates: Requirements 27.1, 27.11**
        #[test]
        fn hostile_layers_stay_inside_the_root(ops in prop::collection::vec(op(), 1..12)) {
            let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
            let t = Tmp::new("prop");
            fs::write(t.0.join("canary"), "untouched").unwrap();
            let parts: Vec<Vec<u8>> = ops
                .iter()
                .map(|o| match o {
                    Op::File(n) => file(n, b"data"),
                    Op::Dir(n) => dir(n),
                    Op::Symlink(n, l) => tar_symlink(n, l),
                    Op::Hardlink(n, l) => entry(n, b'1', b"", l),
                    Op::Device(n) => entry(n, b'3', b"", ""),
                })
                .collect();
            let l = plain(parts);
            let tarball = t.write("img.tar", &docker_save(&[l], false));
            let u = unpack_image(&tarball, &limits()).unwrap();
            let root = fs::canonicalize(u.root()).unwrap();
            let scratch = u.root().parent().unwrap().to_path_buf();
            let mut all = Vec::new();
            every_path(&scratch, &mut all);
            for p in &all {
                prop_assert!(p.starts_with(u.root()), "{p:?} is outside the root");
                let m = fs::symlink_metadata(p).unwrap();
                prop_assert!(m.is_dir() || m.is_file() || m.file_type().is_symlink(), "{p:?}");
                if !m.file_type().is_symlink() {
                    prop_assert_eq!(m.mode() & 0o7000, 0);
                }
                if m.file_type().is_symlink() {
                    prop_assert!(!fs::read_link(p).unwrap().is_absolute());
                    if let Ok(real) = fs::canonicalize(p) {
                        prop_assert!(real.starts_with(&root), "{p:?} -> {real:?}");
                    }
                }
            }
            // The only thing next to the archive is the canary.
            prop_assert_eq!(fs::read_to_string(t.0.join("canary")).unwrap(), "untouched");
            let siblings: Vec<String> = fs::read_dir(&t.0)
                .unwrap()
                .map(|e| e.unwrap().file_name().to_string_lossy().into_owned())
                .collect();
            prop_assert_eq!(siblings.len(), 2, "{:?}", siblings);
            drop(u);
            prop_assert!(!scratch.exists());
        }
    }
}
