//! Image and `--rootfs` scans through the command line (Requirement 27).
//! Archives are built in memory; every test holds `LOCK` because some of
//! them look for scratch directories that a failed run might leave behind.

use super::*;
use std::fs;
use std::sync::Mutex;

static LOCK: Mutex<()> = Mutex::new(());

const KEY: &str = "AKIAUJGBIHHF64QKOJDG";

fn exec(args: &[&str]) -> (i32, String, String) {
    let args: Vec<String> = args.iter().map(|s| (*s).to_owned()).collect();
    let (mut out, mut err) = (Vec::new(), Vec::new());
    let code = run(&args, &Env::empty(), &mut out, &mut err);
    (
        code,
        String::from_utf8(out).unwrap(),
        String::from_utf8(err).unwrap(),
    )
}

struct Dir(PathBuf);

impl Dir {
    fn new(name: &str) -> Dir {
        let p = std::env::temp_dir().join(format!("bellu-scan-img-{name}-{}", std::process::id()));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
    fn s(&self, rel: &str) -> String {
        self.0.join(rel).to_string_lossy().into_owned()
    }
}

impl Drop for Dir {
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

fn tar_entry(name: &str, flag: u8, data: &[u8], link: &str) -> Vec<u8> {
    let mut b = vec![0u8; 512];
    b[..name.len()].copy_from_slice(name.as_bytes());
    b[100..108].copy_from_slice(b"0000644\0");
    b[124..136].copy_from_slice(format!("{:011o}\0", data.len()).as_bytes());
    b[148..156].copy_from_slice(b"        ");
    b[156] = flag;
    b[157..157 + link.len()].copy_from_slice(link.as_bytes());
    b[257..263].copy_from_slice(b"ustar\0");
    let sum: u32 = b.iter().map(|&x| u32::from(x)).sum();
    b[148..156].copy_from_slice(format!("{sum:06o}\0 ").as_bytes());
    b.extend_from_slice(data);
    b.resize(b.len() + (512 - data.len() % 512) % 512, 0);
    b
}

fn tar(parts: Vec<Vec<u8>>) -> Vec<u8> {
    let mut v = parts.concat();
    v.extend(vec![0u8; 1024]);
    v
}

fn file(name: &str, data: &str) -> Vec<u8> {
    tar_entry(name, b'0', data.as_bytes(), "")
}

fn sha(data: &[u8]) -> String {
    use sha2::Digest as _;
    sha2::Sha256::digest(data)
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect()
}

/// A `docker save` archive of one layer, with the layer's diff ID in the config.
fn docker_save(layer: &[u8]) -> (Vec<u8>, String) {
    let diff = format!("sha256:{}", sha(layer));
    let cfg = serde_json::json!({"rootfs": {"type": "layers", "diff_ids": [diff]}}).to_string();
    let m = r#"[{"Config":"c.json","RepoTags":["demo:1"],"Layers":["l0/layer.tar"]}]"#;
    let all = tar(vec![
        file("c.json", &cfg),
        tar_entry("l0/layer.tar", b'0', layer, ""),
        file("manifest.json", m),
    ]);
    (all, diff)
}

const DPKG: &str =
    "Package: zlib1g\nStatus: install ok installed\nVersion: 1:1.2.13\nArchitecture: amd64\n";

fn debian_layer() -> Vec<u8> {
    tar(vec![
        tar_entry("etc/", b'5', b"", ""),
        file("etc/os-release", "ID=debian\nVERSION_ID=\"12\"\n"),
        tar_entry("var/lib/dpkg/", b'5', b"", ""),
        file("var/lib/dpkg/status", DPKG),
        tar_entry("app/", b'5', b"", ""),
        file("app/.gitignore", ".env\n"),
        file("app/.env", &format!("key = {KEY}\n")),
        tar_entry("app/node_modules/", b'5', b"", ""),
        file("app/node_modules/x.env", &format!("key2 = {KEY}\n")),
        // Entries that must never take effect.
        file("../escape", "x"),
        file(".bellu-scan-ignore", "app/.env\n"),
    ])
}

fn parse(out: &str) -> serde_json::Value {
    serde_json::from_str(out).unwrap_or_else(|e| panic!("{e}: {out}"))
}

#[test]
fn an_image_is_unpacked_scanned_and_cleaned_up() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("ok");
    let (bytes, diff) = docker_save(&debian_layer());
    fs::write(d.0.join("demo.tar"), bytes).unwrap();
    let (code, out, err) = exec(&[
        "--no-cache",
        "--engines",
        "secrets,sbom",
        "--format",
        "json",
        &d.s("demo.tar"),
    ]);
    assert_eq!(code, 0, "{err}");
    let v = parse(&out);
    assert_eq!(v["target"], d.s("demo.tar"));
    let findings = v["findings"].as_array().unwrap();
    // The image's own .gitignore and .bellu-scan-ignore do not hide anything,
    // and node_modules is walked.
    let secrets: Vec<&str> = findings
        .iter()
        .filter(|f| f["rule_id"] == "secrets.aws.access-key-id")
        .map(|f| f["file"].as_str().unwrap())
        .collect();
    assert_eq!(secrets, ["app/.env", "app/node_modules/x.env"], "{out}");
    let tag = format!("image-layer:{diff}");
    assert!(
        findings
            .iter()
            .filter(|f| f["rule_id"] == "secrets.aws.access-key-id")
            .all(|f| f["tags"]
                .as_array()
                .unwrap()
                .iter()
                .any(|t| *t == tag.as_str()))
    );
    // The package database is read with the image's own os-release.
    let pkg = v["packages"]
        .as_array()
        .unwrap()
        .iter()
        .find(|p| p["name"] == "zlib1g")
        .unwrap_or_else(|| panic!("{out}"));
    assert!(
        pkg["purl"].as_str().unwrap().contains("distro=debian-12"),
        "{pkg}"
    );
    assert_eq!(pkg["source_file"], "var/lib/dpkg/status");
    let warnings = v["warnings"].as_array().unwrap();
    assert!(
        warnings
            .iter()
            .any(|w| w["message"].as_str().unwrap().contains("`..`")),
        "{out}"
    );
    assert!(
        !warnings.iter().any(|w| w["code"] == "os_release_missing"),
        "{out}"
    );
    assert!(!out.contains(KEY), "raw secret leaked");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn an_image_without_os_release_warns_and_scans_on() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("noos");
    let layer = tar(vec![
        tar_entry("app/", b'5', b"", ""),
        file("app/.env", &format!("k = {KEY}\n")),
    ]);
    fs::write(d.0.join("i.tar"), docker_save(&layer).0).unwrap();
    let (code, out, err) = exec(&[
        "--no-cache",
        "--engines",
        "secrets",
        "--format",
        "json",
        &d.s("i.tar"),
    ]);
    assert_eq!(code, 0, "{err}");
    let v = parse(&out);
    assert!(
        v["warnings"]
            .as_array()
            .unwrap()
            .iter()
            .any(|w| w["code"] == "os_release_missing"),
        "{out}"
    );
    assert_eq!(v["findings"].as_array().unwrap().len(), 1);
}

#[test]
fn a_corrupt_layer_exits_2_and_names_the_layer_digest() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("corrupt");
    let layer = debian_layer();
    let (_, diff) = docker_save(&layer);
    // Same length, one changed byte of file data: the tar is intact, the digest is not.
    let mut bad = layer.clone();
    let at = bad.windows(7).position(|w| w == b"Package").unwrap();
    bad[at] = b'p';
    let cfg = serde_json::json!({"rootfs": {"type": "layers", "diff_ids": [diff]}}).to_string();
    let m = r#"[{"Config":"c.json","Layers":["l0/layer.tar"]}]"#;
    let all = tar(vec![
        file("c.json", &cfg),
        tar_entry("l0/layer.tar", b'0', &bad, ""),
        file("manifest.json", m),
    ]);
    fs::write(d.0.join("bad.tar"), all).unwrap();
    let (code, out, err) = exec(&["--no-cache", "--format", "json", &d.s("bad.tar")]);
    assert_eq!(code, 2, "{out}{err}");
    assert!(out.is_empty(), "no report is written: {out}");
    assert!(err.contains("corrupt image layer"), "{err}");
    assert!(err.contains(&diff), "{err}");
    // A layer cut in the middle.
    let (full, _) = docker_save(&layer);
    let at = full.windows(8).position(|w| w == b"app/.env").unwrap();
    let cut = &full[..at + 700];
    fs::write(d.0.join("cut.tar"), cut).unwrap();
    let (code, _, err) = exec(&["--no-cache", "--format", "json", &d.s("cut.tar")]);
    assert_eq!(code, 2, "{err}");
    assert!(err.contains("corrupt image"), "{err}");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn a_file_that_is_not_an_image_is_not_treated_as_one() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("plainfile");
    fs::write(d.0.join("a.env"), format!("k = {KEY}\n")).unwrap();
    // A tar without a manifest, a gzip file and a text file take the path
    // they took before images existed; none of them is called an image.
    fs::write(d.0.join("p.tar"), tar(vec![file("readme", "hi")])).unwrap();
    for f in ["a.env", "p.tar"] {
        let (_, _, err) = exec(&["--no-cache", "--engines", "secrets", &d.s(f)]);
        assert!(!err.contains("image"), "{f}: {err}");
    }
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn rootfs_scans_a_directory_without_following_links_out_or_trusting_it() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("rootfs");
    let outside = Dir::new("rootfs-outside");
    fs::write(outside.0.join("host.env"), format!("k = {KEY}\n")).unwrap();
    let root = d.0.join("root");
    fs::create_dir_all(root.join("etc")).unwrap();
    fs::create_dir_all(root.join("app")).unwrap();
    fs::write(
        root.join("etc/os-release"),
        "ID=alpine\nVERSION_ID=3.19.1\n",
    )
    .unwrap();
    fs::write(root.join("app/.gitignore"), ".env\n").unwrap();
    fs::write(root.join("app/.env"), format!("k = {KEY}\n")).unwrap();
    // The directory's own ignore file and config must not steer the scan.
    fs::write(root.join(".bellu-scan-ignore"), "app/.env\n").unwrap();
    fs::write(root.join(".bellu-scan.yml"), "engines: [sbom]\n").unwrap();
    // An inline suppression inside the scanned system suppresses nothing.
    fs::write(
        root.join("app/other.env"),
        format!("# bellu-scan:ignore secrets.aws.access-key-id\nk = {KEY}\n"),
    )
    .unwrap();
    // Links that leave the directory.
    std::os::unix::fs::symlink(outside.0.join("host.env"), root.join("app/link.env")).unwrap();
    std::os::unix::fs::symlink(&outside.0, root.join("app/outdir")).unwrap();
    let (code, out, err) = exec(&[
        "--no-cache",
        "--rootfs",
        "--engines",
        "secrets",
        "--format",
        "json",
        &root.to_string_lossy(),
    ]);
    assert_eq!(code, 0, "{err}");
    let v = parse(&out);
    let mut files: Vec<&str> = v["findings"]
        .as_array()
        .unwrap()
        .iter()
        .map(|f| f["file"].as_str().unwrap())
        .collect();
    files.sort_unstable();
    assert_eq!(files, ["app/.env", "app/other.env"], "{out}");
    assert!(
        !out.contains("host.env") || v["skipped"].to_string().contains("symlink"),
        "{out}"
    );
    assert!(
        !v["warnings"]
            .as_array()
            .unwrap()
            .iter()
            .any(|w| w["code"] == "os_release_missing")
    );
}

#[test]
fn rootfs_without_os_release_warns() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("rootfs-noos");
    fs::write(d.0.join("a.txt"), "x").unwrap();
    let (code, out, err) = exec(&[
        "--no-cache",
        "--rootfs",
        "--engines",
        "secrets",
        "--format",
        "json",
        &d.s(""),
    ]);
    assert_eq!(code, 0, "{err}");
    assert!(
        parse(&out)["warnings"]
            .as_array()
            .unwrap()
            .iter()
            .any(|w| w["code"] == "os_release_missing"),
        "{out}"
    );
}

#[test]
fn rootfs_and_image_reject_options_that_do_not_apply() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("flags");
    let (code, _, err) = exec(&["--rootfs", &d.s("nope")]);
    assert_eq!(code, 2);
    assert!(err.contains("--rootfs needs a directory"), "{err}");
    fs::write(d.0.join("f"), "x").unwrap();
    let (code, _, err) = exec(&["--rootfs", &d.s("f")]);
    assert_eq!(code, 2, "{err}");
    let (code, _, err) = exec(&["--rootfs"]);
    assert_eq!(code, 2, "{err}");
    for flag in [
        ["--diff", "HEAD"].as_slice(),
        &["--staged"],
        &["--incremental"],
        &["--git-history"],
        &["--apply-fixes"],
    ] {
        let mut args = vec!["--rootfs"];
        args.extend_from_slice(flag);
        let dir = d.s("");
        args.push(&dir);
        let (code, _, err) = exec(&args);
        assert_eq!(code, 2, "{flag:?}: {err}");
        assert!(err.contains("does not work with --rootfs"), "{err}");
    }
    fs::write(d.0.join("i.tar"), docker_save(&debian_layer()).0).unwrap();
    let (code, _, err) = exec(&["--apply-fixes", &d.s("i.tar")]);
    assert_eq!(code, 2, "{err}");
    assert!(err.contains("an image archive"), "{err}");
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

// ---- task 21.48: registry pull, daemon export, base image ----

use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::os::unix::net::UnixListener;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

fn exec_env(env: &Env, args: &[&str]) -> (i32, String, String) {
    let args: Vec<String> = args.iter().map(|s| (*s).to_owned()).collect();
    let (mut out, mut err) = (Vec::new(), Vec::new());
    let code = run(&args, env, &mut out, &mut err);
    (
        code,
        String::from_utf8(out).unwrap(),
        String::from_utf8(err).unwrap(),
    )
}

type Seen = (String, HashMap<String, String>);
type Handler = dyn Fn(&str, &HashMap<String, String>) -> (u16, Vec<u8>) + Send + Sync;

/// A loopback HTTP server: the handler gets the request path and headers.
struct Fake {
    authority: String,
    seen: Arc<Mutex<Vec<Seen>>>,
    stop: Arc<AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl Fake {
    fn start(h: Arc<Handler>) -> Fake {
        let l = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let authority = format!("127.0.0.1:{}", l.local_addr().unwrap().port());
        let seen = Arc::new(Mutex::new(Vec::new()));
        let stop = Arc::new(AtomicBool::new(false));
        let (seen2, stop2) = (Arc::clone(&seen), Arc::clone(&stop));
        let thread = std::thread::spawn(move || {
            for c in l.incoming() {
                if stop2.load(Ordering::SeqCst) {
                    break;
                }
                let Ok(mut s) = c else { continue };
                let mut r = BufReader::new(s.try_clone().unwrap());
                let mut first = String::new();
                let _ = r.read_line(&mut first);
                let mut headers = HashMap::new();
                loop {
                    let mut line = String::new();
                    if r.read_line(&mut line).is_err() || line == "\r\n" || line.is_empty() {
                        break;
                    }
                    if let Some((k, v)) = line.split_once(':') {
                        headers.insert(k.trim().to_ascii_lowercase(), v.trim().to_owned());
                    }
                }
                let path = first.split(' ').nth(1).unwrap_or("").to_owned();
                seen2.lock().unwrap().push((path.clone(), headers.clone()));
                let (status, body) = h(&path, &headers);
                let mut head = format!("HTTP/1.1 {status} X\r\nContent-Length: {}\r\n", body.len());
                if status == 401 {
                    head.push_str("WWW-Authenticate: Basic realm=\"fake\"\r\n");
                }
                head.push_str("\r\n");
                let _ = s.write_all(head.as_bytes());
                let _ = s.write_all(&body);
                let _ = s.shutdown(std::net::Shutdown::Both);
                let mut sink = Vec::new();
                let _ = r.read_to_end(&mut sink);
            }
        });
        Fake {
            authority,
            seen,
            stop,
            thread: Some(thread),
        }
    }
    fn count(&self) -> usize {
        self.seen.lock().unwrap().len()
    }
}

impl Drop for Fake {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        let _ = std::net::TcpStream::connect(&self.authority);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// An OCI image (one plain layer) served as `team/app:1`.
fn registry_image(layer: &[u8], labels: serde_json::Value) -> (Arc<Handler>, String) {
    let layer_digest = format!("sha256:{}", sha(layer));
    let config = serde_json::json!({
        "architecture": "amd64", "os": "linux",
        "config": {"Labels": labels},
        "rootfs": {"type": "layers", "diff_ids": [layer_digest]},
    })
    .to_string()
    .into_bytes();
    let config_digest = format!("sha256:{}", sha(&config));
    let manifest = serde_json::json!({
        "schemaVersion": 2,
        "mediaType": "application/vnd.oci.image.manifest.v1+json",
        "config": {"digest": config_digest, "size": config.len()},
        "layers": [{"digest": layer_digest, "size": layer.len()}],
    })
    .to_string()
    .into_bytes();
    let (layer, ld) = (layer.to_vec(), layer_digest.clone());
    let h: Arc<Handler> = Arc::new(move |path, _| {
        if path == "/v2/team/app/manifests/1" {
            (200, manifest.clone())
        } else if path == format!("/v2/team/app/blobs/{config_digest}") {
            (200, config.clone())
        } else if path == format!("/v2/team/app/blobs/{ld}") {
            (200, layer.clone())
        } else {
            (404, Vec::new())
        }
    });
    (h, layer_digest)
}

#[test]
fn a_registry_image_is_pulled_scanned_and_cleaned_up() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let (h, _) = registry_image(&debian_layer(), serde_json::json!({}));
    let reg = Fake::start(h);
    let name = format!("{}/team/app:1", reg.authority);
    let (code, out, err) = exec(&[
        "--no-cache",
        "--engines",
        "secrets,sbom",
        "--format",
        "json",
        "--image",
        &name,
        "--insecure-registry",
        &reg.authority,
    ]);
    assert_eq!(code, 0, "{err}");
    let v = parse(&out);
    assert_eq!(v["target"], name);
    let files: Vec<&str> = v["findings"]
        .as_array()
        .unwrap()
        .iter()
        .filter_map(|f| f["file"].as_str())
        .collect();
    assert!(files.contains(&"app/.env"), "{files:?}");
    assert!(
        v["findings"]
            .as_array()
            .unwrap()
            .iter()
            .any(|f| f["tags"].to_string().contains("image-layer:sha256:"))
    );
    // Anonymous pull: no credential header on any request.
    assert!(
        reg.seen
            .lock()
            .unwrap()
            .iter()
            .all(|(_, h)| !h.contains_key("authorization"))
    );
    assert!(leftovers().is_empty(), "{:?}", leftovers());
}

#[test]
fn offline_pull_fails_with_exit_3_and_makes_no_request() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let (h, _) = registry_image(&debian_layer(), serde_json::json!({}));
    let reg = Fake::start(h);
    let name = format!("{}/team/app:1", reg.authority);
    for env in [Env::empty(), Env::with_vars(&[("BELLU_SCAN_OFFLINE", "1")])] {
        let flag: &[&str] = if env.var("BELLU_SCAN_OFFLINE").is_some() {
            &[]
        } else {
            &["--offline"]
        };
        let mut args = vec![
            "--no-cache",
            "--image",
            &name,
            "--insecure-registry",
            &reg.authority,
        ];
        args.extend_from_slice(flag);
        let (code, out, err) = exec_env(&env, &args);
        assert_eq!(code, 3, "{err}");
        assert!(out.is_empty());
        assert!(err.contains(&name) && err.contains("offline"), "{err}");
    }
    assert_eq!(reg.count(), 0);
    assert!(leftovers().is_empty());
}

#[test]
fn an_unreachable_or_refusing_registry_exits_3_with_the_reference_and_no_secret() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let closed = {
        let l = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        format!("127.0.0.1:{}", l.local_addr().unwrap().port())
    };
    let name = format!("{closed}/team/app:1");
    let (code, _, err) = exec(&[
        "--no-cache",
        "--image",
        &name,
        "--insecure-registry",
        &closed,
    ]);
    assert_eq!(code, 3, "{err}");
    assert!(err.contains(&name), "{err}");
    // A registry that demands Basic credentials: over plain HTTP none are sent.
    let reg = Fake::start(Arc::new(|_, _| (401, Vec::new())));
    let name = format!("{}/team/app:1", reg.authority);
    let env = Env::with_vars(&[
        ("BELLU_SCAN_REGISTRY_USER", "alice"),
        ("BELLU_SCAN_REGISTRY_PASSWORD", "hunter2-secret"),
    ]);
    let (code, out, err) = exec_env(
        &env,
        &[
            "--no-cache",
            "--image",
            &name,
            "--insecure-registry",
            &reg.authority,
        ],
    );
    assert_eq!(code, 3, "{err}");
    assert!(err.contains(&name), "{err}");
    assert!(
        !format!("{out}{err}").contains("hunter2-secret") && !err.contains("alice"),
        "{err}"
    );
    assert!(
        reg.seen
            .lock()
            .unwrap()
            .iter()
            .all(|(_, h)| !h.contains_key("authorization"))
    );
    assert!(leftovers().is_empty());
}

#[test]
fn a_pulled_layer_that_does_not_match_its_digest_exits_2_with_the_digest() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let layer = debian_layer();
    let (good, digest) = registry_image(&layer, serde_json::json!({}));
    let mut bad = layer.clone();
    bad[10] ^= 1;
    let bad_layer = bad;
    let ld = digest.clone();
    let h: Arc<Handler> = Arc::new(move |p, hd| {
        if p.ends_with(&ld) {
            (200, bad_layer.clone())
        } else {
            good(p, hd)
        }
    });
    let reg = Fake::start(h);
    let name = format!("{}/team/app:1", reg.authority);
    let (code, out, err) = exec(&[
        "--no-cache",
        "--image",
        &name,
        "--insecure-registry",
        &reg.authority,
    ]);
    assert_eq!(code, 2, "{err}");
    assert!(out.is_empty());
    assert!(
        err.contains("corrupt image layer") && err.contains(&digest),
        "{err}"
    );
    assert!(leftovers().is_empty());
}

/// A fake Docker daemon: answers `GET /images/<name>/get` with `tar`.
fn fake_daemon(sock: &std::path::Path, tar: Vec<u8>) -> std::thread::JoinHandle<String> {
    let l = UnixListener::bind(sock).unwrap();
    std::thread::spawn(move || {
        let (mut s, _) = l.accept().unwrap();
        let mut r = BufReader::new(s.try_clone().unwrap());
        let mut first = String::new();
        r.read_line(&mut first).unwrap();
        loop {
            let mut l = String::new();
            r.read_line(&mut l).unwrap();
            if l == "\r\n" || l.is_empty() {
                break;
            }
        }
        let head = format!(
            "HTTP/1.1 200 OK\r\nContent-Type: application/x-tar\r\nContent-Length: {}\r\n\r\n",
            tar.len()
        );
        let _ = s.write_all(head.as_bytes());
        let _ = s.write_all(&tar);
        first
    })
}

#[test]
fn a_daemon_image_is_exported_scanned_and_cleaned_up() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("daemon");
    let sock = d.0.join("docker.sock");
    let (tar_bytes, _) = docker_save(&debian_layer());
    let h = fake_daemon(&sock, tar_bytes);
    let host = format!("unix://{}", sock.display());
    let env = Env::with_vars(&[("DOCKER_HOST", &host)]);
    let (code, out, err) = exec_env(
        &env,
        &[
            "--no-cache",
            "--engines",
            "secrets,sbom",
            "--format",
            "json",
            "--image",
            "demo:1",
            "--image-source",
            "daemon",
        ],
    );
    assert_eq!(code, 0, "{err}");
    let v = parse(&out);
    assert_eq!(v["target"], "demo:1");
    assert!(
        v["findings"]
            .as_array()
            .unwrap()
            .iter()
            .any(|f| f["file"] == "app/.env")
    );
    assert_eq!(h.join().unwrap(), "GET /images/demo:1/get HTTP/1.1\r\n");
    assert!(leftovers().is_empty());
}

#[test]
fn an_unreachable_daemon_exits_3_and_bad_option_mixes_exit_2() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("nodaemon");
    let host = format!("unix://{}", d.s("none.sock"));
    let env = Env::with_vars(&[("DOCKER_HOST", &host)]);
    let (code, out, err) = exec_env(
        &env,
        &[
            "--no-cache",
            "--image",
            "demo:1",
            "--image-source",
            "daemon",
        ],
    );
    assert_eq!(code, 3, "{err}");
    assert!(
        out.is_empty() && err.contains("not reachable") && err.contains("demo:1"),
        "{err}"
    );
    let env = Env::with_vars(&[("DOCKER_HOST", "tcp://10.0.0.1:2375")]);
    let (code, _, err) = exec_env(&env, &["--image", "demo:1", "--image-source", "daemon"]);
    assert_eq!(code, 3, "{err}");
    // Usage errors: exit 2.
    for args in [
        vec![
            "--image",
            "demo:1",
            "--image-source",
            "daemon",
            "--platform",
            "linux/arm64",
        ],
        vec!["--image", "Bad Ref"],
        vec!["--image", "x", "--platform", "nonsense"],
        vec!["--image", "x", "--rootfs"],
        vec!["--image", "x", "/tmp"],
        vec!["--platform", "linux/amd64", "/tmp"],
        vec!["--image", "x", "--diff", "HEAD"],
    ] {
        let (code, _, err) = exec(&args);
        assert_eq!(code, 2, "{args:?}: {err}");
    }
    assert!(leftovers().is_empty());
}

fn docker_save_labels(layer: &[u8], labels: serde_json::Value) -> Vec<u8> {
    let diff = format!("sha256:{}", sha(layer));
    let cfg = serde_json::json!({"config": {"Labels": labels}, "rootfs": {"type": "layers", "diff_ids": [diff]}}).to_string();
    let m = r#"[{"Config":"c.json","RepoTags":["demo:1"],"Layers":["l0/layer.tar"]}]"#;
    tar(vec![
        file("c.json", &cfg),
        tar_entry("l0/layer.tar", b'0', layer, ""),
        file("manifest.json", m),
    ])
}

#[test]
fn a_base_image_label_without_a_lookup_gives_a_warning_not_a_finding() {
    let _g = LOCK.lock().unwrap_or_else(|p| p.into_inner());
    let d = Dir::new("base");
    let labels = |n: &str| serde_json::json!({"org.opencontainers.image.base.name": n});
    let run_with = |name: &str, extra: &[&str]| {
        fs::write(
            d.0.join("b.tar"),
            docker_save_labels(&debian_layer(), labels(name)),
        )
        .unwrap();
        let mut args = vec!["--no-cache", "--engines", "sbom,vuln", "--format", "json"];
        args.extend_from_slice(extra);
        let p = d.s("b.tar");
        args.push(&p);
        let (code, out, err) = exec(&args);
        assert_eq!(code, 0, "{err}");
        parse(&out)
    };
    let warn = |v: &serde_json::Value| -> Vec<String> {
        v["warnings"]
            .as_array()
            .unwrap()
            .iter()
            .filter(|w| w["code"] == "base_image_update_unknown")
            .map(|w| w["message"].as_str().unwrap().to_owned())
            .collect()
    };
    // Offline: the base image is named, the lookup is not made.
    let v = run_with("docker.io/library/debian:12-slim", &["--offline"]);
    let w = warn(&v);
    assert_eq!(w.len(), 1, "{v}");
    assert!(
        w[0].contains("docker.io/library/debian:12-slim") && w[0].contains("offline"),
        "{w:?}"
    );
    assert!(
        v["findings"]
            .as_array()
            .unwrap()
            .iter()
            .all(|f| f["rule_id"] != "vuln.base-image-update")
    );
    // A base registry that is not a public https name is never contacted.
    let v = run_with("localhost:5000/base:12", &["--offline"]);
    assert_eq!(warn(&v).len(), 1);
    // Without the vuln engine nothing is looked up.
    let p = d.s("b.tar");
    let (code, out, _) = exec(&["--no-cache", "--engines", "sbom", "--format", "json", &p]);
    assert_eq!(code, 0);
    assert!(warn(&parse(&out)).is_empty());
    // No label: nothing to say.
    fs::write(d.0.join("n.tar"), docker_save(&debian_layer()).0).unwrap();
    let (_, out, _) = exec(&[
        "--no-cache",
        "--engines",
        "sbom,vuln",
        "--offline",
        "--format",
        "json",
        &d.s("n.tar"),
    ]);
    assert!(warn(&parse(&out)).is_empty());
}
