//! The registry client against an in-process fake registry on a loopback
//! socket (plain HTTP, listed as an insecure registry). No test needs the
//! internet.
use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::net::TcpListener;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::thread;

use bellu_scan_core::image::{ImageLimits, Reference, unpack_image};
use sha2::{Digest as _, Sha256};

use super::*;

fn sha(data: &[u8]) -> String {
    format!(
        "sha256:{}",
        Sha256::digest(data)
            .iter()
            .map(|b| format!("{b:02x}"))
            .collect::<String>()
    )
}

#[derive(Clone, Debug)]
struct Req {
    path: String,
    headers: HashMap<String, String>,
}

struct Resp {
    status: u16,
    headers: Vec<(String, String)>,
    body: Vec<u8>,
}

impl Resp {
    fn ok(body: &[u8]) -> Resp {
        Resp {
            status: 200,
            headers: vec![],
            body: body.to_vec(),
        }
    }
    fn status(status: u16) -> Resp {
        Resp {
            status,
            headers: vec![],
            body: vec![],
        }
    }
    fn with(mut self, k: &str, v: &str) -> Resp {
        self.headers.push((k.to_owned(), v.to_owned()));
        self
    }
}

type Handler = dyn Fn(&Req) -> Resp + Send + Sync;

struct Server {
    authority: String,
    log: Arc<Mutex<Vec<Req>>>,
    stop: Arc<AtomicBool>,
    thread: Option<thread::JoinHandle<()>>,
}

impl Server {
    fn start(handler: Arc<Handler>) -> Server {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let authority = format!("127.0.0.1:{}", l.local_addr().unwrap().port());
        let log = Arc::new(Mutex::new(Vec::new()));
        let stop = Arc::new(AtomicBool::new(false));
        let (log2, stop2) = (Arc::clone(&log), Arc::clone(&stop));
        let thread = thread::spawn(move || {
            for conn in l.incoming() {
                if stop2.load(Ordering::SeqCst) {
                    break;
                }
                let Ok(mut s) = conn else { continue };
                let mut r = BufReader::new(s.try_clone().unwrap());
                let mut first = String::new();
                if r.read_line(&mut first).is_err() {
                    continue;
                }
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
                let req = Req { path, headers };
                log2.lock().unwrap().push(req.clone());
                let resp = handler(&req);
                let mut head = format!(
                    "HTTP/1.1 {} X\r\nContent-Length: {}\r\n",
                    resp.status,
                    resp.body.len()
                );
                for (k, v) in &resp.headers {
                    head.push_str(&format!("{k}: {v}\r\n"));
                }
                head.push_str("\r\n");
                let _ = s.write_all(head.as_bytes());
                let _ = s.write_all(&resp.body);
                let _ = s.shutdown(std::net::Shutdown::Both);
                let mut sink = Vec::new();
                let _ = r.read_to_end(&mut sink);
            }
        });
        Server {
            authority,
            log,
            stop,
            thread: Some(thread),
        }
    }

    fn requests(&self) -> Vec<Req> {
        self.log.lock().unwrap().clone()
    }
}

impl Drop for Server {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        let _ = std::net::TcpStream::connect(&self.authority);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// A one-layer image, with a manifest, a config and blobs by digest.
struct Image {
    blobs: HashMap<String, Vec<u8>>,
    manifest: Vec<u8>,
    manifest_digest: String,
    layer_digest: String,
}

fn file_entry(name: &str, data: &str) -> Vec<u8> {
    let mut v = tarwrite::header(name, data.len() as u64).unwrap().to_vec();
    v.extend_from_slice(data.as_bytes());
    v.resize(v.len() + tarwrite::padding(data.len() as u64), 0);
    v
}

use bellu_scan_core::image::tarwrite;

fn image(extra_label: Option<(&str, &str)>) -> Image {
    let mut layer = Vec::new();
    layer.extend(file_entry(
        "etc/os-release",
        "ID=debian\nVERSION_ID=\"12\"\n",
    ));
    layer.extend(file_entry("app/hello.txt", "hello from the registry\n"));
    layer.extend_from_slice(&tarwrite::END);
    let layer_digest = sha(&layer);
    let mut labels = serde_json::Map::new();
    if let Some((k, v)) = extra_label {
        labels.insert(k.to_owned(), v.into());
    }
    let config = serde_json::json!({
        "architecture": "amd64", "os": "linux",
        "config": {"Labels": labels},
        "rootfs": {"type": "layers", "diff_ids": [layer_digest]},
    })
    .to_string()
    .into_bytes();
    let config_digest = sha(&config);
    let manifest = serde_json::json!({
        "schemaVersion": 2,
        "mediaType": "application/vnd.oci.image.manifest.v1+json",
        "config": {"mediaType": "application/vnd.oci.image.config.v1+json", "digest": config_digest, "size": config.len()},
        "layers": [{"mediaType": "application/vnd.oci.image.layer.v1.tar", "digest": layer_digest, "size": layer.len()}],
    })
    .to_string()
    .into_bytes();
    let manifest_digest = sha(&manifest);
    let mut blobs = HashMap::new();
    blobs.insert(config_digest, config);
    blobs.insert(layer_digest.clone(), layer);
    Image {
        blobs,
        manifest,
        manifest_digest,
        layer_digest,
    }
}

/// Serves `img` under `team/app` for tag `1` and by digest.
fn plain_registry(img: Arc<Image>) -> Arc<Handler> {
    Arc::new(move |r: &Req| {
        let p = r.path.as_str();
        if p == "/v2/team/app/manifests/1"
            || p == format!("/v2/team/app/manifests/{}", img.manifest_digest)
        {
            return Resp::ok(&img.manifest)
                .with("Content-Type", "application/vnd.oci.image.manifest.v1+json");
        }
        if let Some(d) = p.strip_prefix("/v2/team/app/blobs/") {
            return match img.blobs.get(d) {
                Some(b) => Resp::ok(b),
                None => Resp::status(404),
            };
        }
        Resp::status(404)
    })
}

fn opts(authority: &str) -> RegistryOptions {
    RegistryOptions {
        insecure: vec![authority.to_owned()],
        timeout: Duration::from_secs(10),
        ..RegistryOptions::new()
    }
}

fn scratch(name: &str) -> PathBuf {
    let p = std::env::temp_dir().join(format!("bs-registry-{name}-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&p);
    std::fs::create_dir_all(&p).unwrap();
    p
}

use std::path::PathBuf;
use std::time::Duration;

#[test]
fn pulls_an_image_into_an_archive_that_unpacks() {
    let img = Arc::new(image(None));
    let srv = Server::start(plain_registry(Arc::clone(&img)));
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("ok");
    let dest = d.join("image.tar");
    let pulled = pull(&r, &opts(&srv.authority), &dest).unwrap();
    assert_eq!(pulled.manifest_digest, img.manifest_digest);
    assert_eq!((pulled.layers, pulled.bytes > 0), (1, true));
    let un = unpack_image(&dest, &ImageLimits::default()).unwrap();
    assert_eq!(
        std::fs::read_to_string(un.root().join("app/hello.txt")).unwrap(),
        "hello from the registry\n"
    );
    assert_eq!(un.name(), r.to_string());
    assert_eq!(un.layers()[0].digest, img.layer_digest);
    // Anonymous: no request carried an Authorization header.
    assert!(
        srv.requests()
            .iter()
            .all(|q| !q.headers.contains_key("authorization"))
    );
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn a_digest_reference_is_verified_against_the_manifest() {
    let img = Arc::new(image(None));
    let srv = Server::start(plain_registry(Arc::clone(&img)));
    let d = scratch("dig");
    let good = Reference::parse(&format!(
        "{}/team/app@{}",
        srv.authority, img.manifest_digest
    ))
    .unwrap();
    pull(&good, &opts(&srv.authority), &d.join("a.tar")).unwrap();
    // The server answers with the manifest for a digest that is not its hash.
    let wrong = format!("sha256:{}", "0".repeat(64));
    let bad = Reference::parse(&format!("{}/team/app@{wrong}", srv.authority)).unwrap();
    let h: Arc<Handler> = {
        let img = Arc::clone(&img);
        Arc::new(move |_r: &Req| Resp::ok(&img.manifest))
    };
    let srv2 = Server::start(h);
    let bad = Reference {
        registry: srv2.authority.clone(),
        ..bad
    };
    let e = pull(&bad, &opts(&srv2.authority), &d.join("b.tar")).unwrap_err();
    assert!(
        matches!(
            e,
            RegistryError::Digest {
                kind: BlobKind::Manifest,
                ..
            }
        ),
        "{e:?}"
    );
    assert!(!d.join("b.tar").exists());
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn bearer_token_flow_never_sends_credentials_over_http() {
    let img = Arc::new(image(None));
    let inner = plain_registry(Arc::clone(&img));
    let authority = Arc::new(Mutex::new(String::new()));
    let a2 = Arc::clone(&authority);
    let h: Arc<Handler> = Arc::new(move |r: &Req| {
        if r.path.starts_with("/token") {
            assert!(
                r.path.contains("service=fake")
                    && r.path.contains("scope=repository%3Ateam%2Fapp%3Apull"),
                "{}",
                r.path
            );
            return Resp::ok(br#"{"token":"tok123"}"#);
        }
        match r.headers.get("authorization").map(String::as_str) {
            Some("Bearer tok123") => inner(r),
            _ => Resp::status(401).with(
                "WWW-Authenticate",
                &format!(
                    r#"Bearer realm="http://{}/token",service="fake",scope="repository:team/app:pull""#,
                    a2.lock().unwrap()
                ),
            ),
        }
    });
    let srv = Server::start(h);
    *authority.lock().unwrap() = srv.authority.clone();
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("bearer");
    let mut o = opts(&srv.authority);
    o.credentials = Credentials::new("alice", "hunter2");
    let pulled = pull(&r, &o, &d.join("i.tar")).unwrap();
    assert_eq!(pulled.layers, 1);
    let reqs = srv.requests();
    assert!(reqs.iter().any(|q| q.path.starts_with("/token")));
    // Plain HTTP carries no Basic credential, to the registry or the token service.
    assert!(reqs.iter().all(|q| {
        q.headers
            .get("authorization")
            .is_none_or(|a| a.starts_with("Bearer "))
    }));
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn a_token_service_that_is_not_allowed_is_an_auth_error_and_nothing_leaks() {
    let h: Arc<Handler> = Arc::new(|_r: &Req| {
        Resp::status(401).with(
            "WWW-Authenticate",
            r#"Bearer realm="http://10.255.255.1/token",service="x""#,
        )
    });
    let srv = Server::start(h);
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("realm");
    let mut o = opts(&srv.authority);
    o.credentials = Credentials::new("alice", "hunter2");
    let e = pull(&r, &o, &d.join("i.tar")).unwrap_err();
    assert!(matches!(e, RegistryError::Auth(_)), "{e:?}");
    let shown = format!("{e} {e:?} {o:?}");
    assert!(
        !shown.contains("hunter2") && !shown.contains("alice"),
        "{shown}"
    );
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn blob_redirect_to_another_host_drops_the_authorization_header() {
    let img = Arc::new(image(None));
    let cdn_blobs = img.blobs.clone();
    let cdn = Server::start(Arc::new(move |r: &Req| {
        match r.path.strip_prefix("/cdn/").and_then(|d| cdn_blobs.get(d)) {
            Some(b) => Resp::ok(b),
            None => Resp::status(404),
        }
    }));
    let token_srv = Server::start(Arc::new(|_r: &Req| Resp::ok(br#"{"token":"t"}"#)));
    let h2: Arc<Handler> = {
        let token = token_srv.authority.clone();
        let img2 = Arc::clone(&img);
        let cdn_authority = cdn.authority.clone();
        let inner = plain_registry(Arc::clone(&img));
        Arc::new(move |r: &Req| {
            if r.headers.get("authorization").map(String::as_str) != Some("Bearer t") {
                return Resp::status(401).with(
                    "WWW-Authenticate",
                    &format!("Bearer realm=\"http://{token}/token\",service=\"s\""),
                );
            }
            if r.path.ends_with(&img2.layer_digest) {
                return Resp::status(307).with(
                    "Location",
                    &format!("http://{cdn_authority}/cdn/{}", img2.layer_digest),
                );
            }
            inner(r)
        })
    };
    let srv = Server::start(h2);
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("cdn");
    let mut o = opts(&srv.authority);
    o.insecure.push(cdn.authority.clone());
    o.insecure.push(token_srv.authority.clone());
    pull(&r, &o, &d.join("i.tar")).unwrap();
    let cdn_reqs = cdn.requests();
    assert_eq!(cdn_reqs.len(), 1, "{cdn_reqs:?}");
    assert!(
        !cdn_reqs[0].headers.contains_key("authorization"),
        "token leaked to the CDN"
    );
    // A redirect to a host that is not allowed is refused.
    let mut o2 = opts(&srv.authority);
    o2.insecure.push(token_srv.authority.clone());
    let e = pull(&r, &o2, &d.join("j.tar")).unwrap_err();
    assert!(
        matches!(&e, RegistryError::Network(m) if m.contains("not allowed")),
        "{e:?}"
    );
    assert!(!d.join("j.tar").exists());
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn a_damaged_layer_is_a_digest_error_naming_the_layer_and_leaves_no_file() {
    let img = Arc::new(image(None));
    let mut bad = img.blobs.clone();
    let layer = bad.get_mut(&img.layer_digest).unwrap();
    let n = layer.len() / 2;
    layer[n] ^= 0xff;
    let tampered = Arc::new(Image {
        blobs: bad,
        manifest: img.manifest.clone(),
        manifest_digest: img.manifest_digest.clone(),
        layer_digest: img.layer_digest.clone(),
    });
    let srv = Server::start(plain_registry(tampered));
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("bad");
    let e = pull(&r, &opts(&srv.authority), &d.join("i.tar")).unwrap_err();
    match &e {
        RegistryError::Digest {
            kind: BlobKind::Layer,
            digest,
            ..
        } => assert_eq!(digest, &img.layer_digest),
        other => panic!("{other:?}"),
    }
    assert!(e.to_string().contains(&img.layer_digest));
    assert!(!d.join("i.tar").exists());
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn offline_makes_no_request_and_limits_stop_before_any_blob() {
    let img = Arc::new(image(None));
    let srv = Server::start(plain_registry(Arc::clone(&img)));
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("off");
    let mut o = opts(&srv.authority);
    o.offline = true;
    assert_eq!(
        pull(&r, &o, &d.join("i.tar")).unwrap_err(),
        RegistryError::Offline
    );
    assert_eq!(list_tags(&r, &o).unwrap_err(), RegistryError::Offline);
    assert!(srv.requests().is_empty());
    assert!(!d.join("i.tar").exists());
    let mut o = opts(&srv.authority);
    o.max_bytes = 10;
    assert!(matches!(
        pull(&r, &o, &d.join("i.tar")).unwrap_err(),
        RegistryError::Limit(_)
    ));
    assert!(srv.requests().iter().all(|q| !q.path.contains("/blobs/")));
    let mut o = opts(&srv.authority);
    o.max_layers = 0;
    assert!(matches!(
        pull(&r, &o, &d.join("i.tar")).unwrap_err(),
        RegistryError::Limit(_)
    ));
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn a_multi_platform_index_selects_the_requested_platform() {
    let amd = image(Some(("arch", "amd")));
    let arm = image(Some(("arch", "arm")));
    let mut blobs = amd.blobs.clone();
    blobs.extend(arm.blobs.clone());
    let index = serde_json::json!({
        "schemaVersion": 2,
        "mediaType": "application/vnd.oci.image.index.v1+json",
        "manifests": [
            {"digest": amd.manifest_digest, "size": amd.manifest.len(), "platform": {"os": "linux", "architecture": "amd64"}},
            {"digest": "sha256:".to_owned() + &"1".repeat(64), "size": 1, "platform": {"os": "unknown", "architecture": "unknown"},
             "annotations": {"vnd.docker.reference.type": "attestation-manifest"}},
            {"digest": arm.manifest_digest, "size": arm.manifest.len(), "platform": {"os": "linux", "architecture": "arm64", "variant": "v8"}},
        ],
    })
    .to_string()
    .into_bytes();
    let (am, rm) = (amd.manifest.clone(), arm.manifest.clone());
    let (ad, rd) = (amd.manifest_digest.clone(), arm.manifest_digest.clone());
    let srv = Server::start(Arc::new(move |r: &Req| {
        let p = r.path.as_str();
        if p == "/v2/team/app/manifests/1" {
            Resp::ok(&index)
        } else if p == format!("/v2/team/app/manifests/{ad}") {
            Resp::ok(&am)
        } else if p == format!("/v2/team/app/manifests/{rd}") {
            Resp::ok(&rm)
        } else if let Some(b) = p
            .strip_prefix("/v2/team/app/blobs/")
            .and_then(|d| blobs.get(d))
        {
            Resp::ok(b)
        } else {
            Resp::status(404)
        }
    }));
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    let d = scratch("plat");
    let mut o = opts(&srv.authority);
    o.platform = Platform::parse("linux/arm64").unwrap();
    let p = pull(&r, &o, &d.join("arm.tar")).unwrap();
    assert_eq!(p.manifest_digest, arm.manifest_digest);
    o.platform = Platform::parse("linux/amd64").unwrap();
    assert_eq!(
        pull(&r, &o, &d.join("amd.tar")).unwrap().manifest_digest,
        amd.manifest_digest
    );
    o.platform = Platform::parse("linux/s390x").unwrap();
    let e = pull(&r, &o, &d.join("s.tar")).unwrap_err();
    assert!(
        matches!(&e, RegistryError::Unsupported(m) if m.contains("linux/amd64") && m.contains("linux/arm64/v8") && !m.contains("unknown")),
        "{e}"
    );
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn missing_images_and_server_errors_are_reported_without_secrets() {
    let srv = Server::start(Arc::new(|r: &Req| {
        if r.path.contains("/gone/") {
            Resp::status(404)
        } else {
            Resp::status(500)
        }
    }));
    let d = scratch("err");
    let o = opts(&srv.authority);
    let r = Reference::parse(&format!("{}/gone/app:1", srv.authority)).unwrap();
    assert!(matches!(
        pull(&r, &o, &d.join("a.tar")).unwrap_err(),
        RegistryError::NotFound(_)
    ));
    let r = Reference::parse(&format!("{}/team/app:1", srv.authority)).unwrap();
    assert!(
        matches!(pull(&r, &o, &d.join("b.tar")).unwrap_err(), RegistryError::Network(m) if m.contains("500"))
    );
    let _ = std::fs::remove_dir_all(d);
}

#[test]
fn tags_are_listed_across_pages() {
    let srv_auth = Arc::new(Mutex::new(String::new()));
    let a = Arc::clone(&srv_auth);
    let srv = Server::start(Arc::new(move |r: &Req| {
        if r.path.contains("last=b") {
            Resp::ok(br#"{"name":"team/app","tags":["12-slim","not a tag","14-slim"]}"#)
        } else {
            Resp::ok(br#"{"name":"team/app","tags":["11-slim","latest"]}"#).with(
                "Link",
                &format!(
                    "<http://{}/v2/team/app/tags/list?n=1000&last=b>; rel=\"next\"",
                    a.lock().unwrap()
                ),
            )
        }
    }));
    *srv_auth.lock().unwrap() = srv.authority.clone();
    let r = Reference::parse(&format!("{}/team/app:11-slim", srv.authority)).unwrap();
    let tags = list_tags(&r, &opts(&srv.authority)).unwrap();
    assert_eq!(tags, ["11-slim", "latest", "12-slim", "14-slim"]);
    assert_eq!(
        bellu_scan_core::image::base::newer_tag("11-slim", &tags),
        Some("14-slim")
    );
}
