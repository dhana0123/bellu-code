//! Client tests against an in-process fake transport; nothing here opens a
//! socket (Req 14.20).
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime};

use bellu_scan_cache::{Cache, CacheOptions, ManualClock};
use serde_json::{Value, json};

use crate::client::{
    ApiKey, ClientConfig, VulnClient, WARN_INVALID_RESPONSE, WARN_STALE_CACHE, WARN_UNRESOLVED,
};
use crate::transport::{HttpRequest, HttpResponse, Method, Transport, TransportError};
use crate::{Record, Source};

const KEY: &str = "sk-test-0123456789";

type Handler = dyn Fn(&HttpRequest) -> Result<HttpResponse, TransportError> + Send + Sync;

struct Fake {
    handler: Box<Handler>,
    log: Mutex<Vec<HttpRequest>>,
}

impl Fake {
    fn new(
        h: impl Fn(&HttpRequest) -> Result<HttpResponse, TransportError> + Send + Sync + 'static,
    ) -> Self {
        Fake {
            handler: Box::new(h),
            log: Mutex::default(),
        }
    }
    fn requests(&self) -> Vec<HttpRequest> {
        self.log.lock().unwrap().clone()
    }
    fn count(&self, needle: &str) -> usize {
        self.requests()
            .iter()
            .filter(|r| r.url.contains(needle))
            .count()
    }
}

impl Transport for Fake {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, TransportError> {
        self.log.lock().unwrap().push(req.clone());
        (self.handler)(req)
    }
}

type Reply = fn(&HttpRequest) -> Result<HttpResponse, TransportError>;

fn ok(v: &Value) -> Result<HttpResponse, TransportError> {
    Ok(HttpResponse {
        status: 200,
        body: serde_json::to_vec(v).unwrap(),
    })
}

fn status(code: u16) -> Result<HttpResponse, TransportError> {
    Ok(HttpResponse {
        status: code,
        body: b"{}".to_vec(),
    })
}

fn queries(req: &HttpRequest) -> Vec<Value> {
    let v: Value = serde_json::from_slice(&req.body).unwrap();
    v["queries"].as_array().unwrap().clone()
}

fn advisory(id: &str) -> Value {
    json!({"id": id, "aliases": [], "affected": [{"package": {"ecosystem": "npm", "name": "lodash"},
        "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "4.17.21"}]}]}]})
}

/// BSKG answers every purl with `ok` and one advisory per purl ending in `a`.
fn bskg_all_ok(req: &HttpRequest) -> Result<HttpResponse, TransportError> {
    let results: Vec<Value> = queries(req)
        .iter()
        .map(|q| {
            let p = q["purl"].as_str().unwrap();
            let advs = if p.ends_with('a') || p.contains("/xa@") {
                vec![advisory("GHSA-1")]
            } else {
                vec![]
            };
            json!({"purl": p, "status": "ok", "advisories": advs, "next_page_token": null})
        })
        .collect();
    ok(&json!({"schema": 1, "generated_at": "2025-01-01T00:00:00Z", "results": results}))
}

/// OSV: every purl has vuln `GHSA-9` unless the id list says otherwise.
fn osv_handler(req: &HttpRequest) -> Result<HttpResponse, TransportError> {
    if req.url.ends_with("/v1/querybatch") {
        let results: Vec<Value> = queries(req)
            .iter()
            .map(|_| json!({"vulns": [{"id": "GHSA-9", "modified": "x"}]}))
            .collect();
        ok(&json!({ "results": results }))
    } else if req.url.ends_with("/v1/vulns/GHSA-9") {
        ok(&advisory("GHSA-9"))
    } else {
        status(404)
    }
}

fn route(
    bskg: fn(&HttpRequest) -> Result<HttpResponse, TransportError>,
    osv: fn(&HttpRequest) -> Result<HttpResponse, TransportError>,
) -> Fake {
    Fake::new(move |r| {
        if r.url.contains("bskg.test") {
            bskg(r)
        } else {
            osv(r)
        }
    })
}

fn cfg() -> ClientConfig {
    ClientConfig {
        bskg_url: Some("https://bskg.test/v1/".to_owned()),
        bskg_key: Some(ApiKey::new(KEY)),
        ..ClientConfig::default()
    }
}

static N: AtomicU64 = AtomicU64::new(0);

struct Dir(PathBuf);
impl Dir {
    fn new() -> Self {
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-vuln-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = std::fs::remove_dir_all(&p);
        std::fs::create_dir_all(&p).unwrap();
        Dir(p)
    }
    fn path(&self) -> &Path {
        &self.0
    }
}
impl Drop for Dir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn cache(dir: &Dir, clock: &Arc<ManualClock>, max: u64) -> Cache {
    let mut o = CacheOptions::new(dir.path());
    o.clock = clock.clone();
    o.advisory_max_bytes = max;
    Cache::open(o)
}

fn clock() -> Arc<ManualClock> {
    Arc::new(ManualClock::new(
        SystemTime::UNIX_EPOCH + Duration::from_secs(1_700_000_000),
    ))
}

fn purls(n: usize) -> Vec<String> {
    (0..n)
        .map(|i| format!("pkg:npm/p{i:05}@1.0.{}", if i % 2 == 0 { "a" } else { "b" }))
        .collect()
}

#[test]
fn batches_of_at_most_1000_and_only_purls_leave() {
    let fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let mut input = purls(2500);
    input.push("pkg:maven/org.x/y@1.0?repository_url=https://corp.example/m#sub".to_owned());
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(&input);
    assert!(l.unresolved.is_empty() && l.failure.is_none());
    let reqs = fake.requests();
    assert_eq!(reqs.len(), 3);
    let mut seen = 0;
    for r in &reqs {
        assert_eq!(r.method, Method::Post);
        assert_eq!(r.url, "https://bskg.test/v1/advisories/batch");
        let qs = queries(r);
        assert!(qs.len() <= 1000);
        for q in qs {
            assert_eq!(q.as_object().unwrap().len(), 1, "only the purl: {q}");
            let p = q["purl"].as_str().unwrap();
            assert!(p.starts_with("pkg:") && !p.contains('?') && !p.contains('#'));
            seen += 1;
        }
        assert_eq!(r.timeout, Duration::from_secs(20));
    }
    assert_eq!(seen, 2501);
    assert_eq!(l.resolved["pkg:maven/org.x/y@1.0"].source, Source::Bskg);
    let body = String::from_utf8_lossy(&reqs[0].body).into_owned();
    assert!(!body.contains(KEY));
}

#[test]
fn key_goes_only_in_the_bskg_authorization_header() {
    let fake = route(|_| status(503), osv_handler);
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = cfg();
    let l = VulnClient::new(&config, &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(l.resolved["pkg:npm/a@1"].source, Source::Osv);
    for r in fake.requests() {
        let bskg = r.url.contains("bskg.test");
        assert_eq!(
            r.header("authorization"),
            bskg.then(|| format!("Bearer {KEY}")).as_deref()
        );
        assert!(!r.url.contains(KEY));
        assert!(r.header("user-agent").unwrap().starts_with("bellu-scan/"));
        assert!(!format!("{r:?}").contains(KEY));
    }
    assert!(!format!("{config:?}").contains(KEY));
    let text = format!("{:?}", l.warnings);
    assert!(!text.contains(KEY));
}

#[test]
fn bskg_ok_with_no_advisories_resolves_and_not_covered_falls_to_osv() {
    let fake = route(
        |r| {
            let results: Vec<Value> = queries(r)
                .iter()
                .map(|q| {
                    let p = q["purl"].as_str().unwrap();
                    let st = if p.contains("odd") {
                        "not_covered"
                    } else {
                        "ok"
                    };
                    json!({"purl": p, "status": st, "advisories": []})
                })
                .collect();
            ok(&json!({"schema": 1, "results": results}))
        },
        osv_handler,
    );
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let l =
        VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/clean@1", "pkg:npm/odd@1"]);
    assert_eq!(l.resolved["pkg:npm/clean@1"].source, Source::Bskg);
    assert!(l.resolved["pkg:npm/clean@1"].advisories.is_empty());
    assert_eq!(l.resolved["pkg:npm/odd@1"].source, Source::Osv);
    let osv: Vec<_> = fake
        .requests()
        .into_iter()
        .filter(|r| r.url.ends_with("/v1/querybatch"))
        .collect();
    assert_eq!(osv.len(), 1);
    assert_eq!(
        queries(&osv[0]),
        vec![json!({"package": {"purl": "pkg:npm/odd@1"}})]
    );
}

#[test]
fn bskg_failures_fall_back_and_both_failing_names_both() {
    for code in [429, 500, 503] {
        let fake = Fake::new(move |_| status(code));
        let dir = Dir::new();
        let c = cache(&dir, &clock(), u64::MAX);
        let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
        assert_eq!(l.unresolved, vec!["pkg:npm/a@1"]);
        assert_eq!(
            l.failure.unwrap(),
            format!("bskg: http {code}; osv: http {code}")
        );
        let w = l
            .warnings
            .iter()
            .find(|w| w.code == WARN_UNRESOLVED)
            .unwrap();
        assert!(w.message.starts_with("1 purl(s)"));
    }
    let fake = Fake::new(|r| {
        if r.url.contains("bskg.test") {
            Err(TransportError::Timeout)
        } else {
            osv_handler(r)
        }
    });
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(l.resolved["pkg:npm/a@1"].source, Source::Osv);
    assert!(l.failure.is_none());
}

#[test]
fn invalid_responses_are_discarded_with_a_warning_naming_the_source() {
    let bad: [Reply; 5] = [
        |_| ok(&json!({"schema": 2, "results": []})),
        |_| ok(&json!({"schema": 1, "results": []})),
        |r| {
            let results: Vec<Value> = queries(r)
                .iter()
                .map(|_| json!({"purl": "pkg:npm/other@9", "status": "ok"}))
                .collect();
            ok(&json!({"schema": 1, "results": results}))
        },
        |r| {
            let results: Vec<Value> = queries(r)
                .iter()
                .map(|q| json!({"purl": q["purl"], "status": "ok", "advisories": [{"id": ""}]}))
                .collect();
            ok(&json!({"schema": 1, "results": results}))
        },
        |_| {
            Ok(HttpResponse {
                status: 200,
                body: b"<html>".to_vec(),
            })
        },
    ];
    for h in bad {
        let fake = route(h, |_| Err(TransportError::Timeout));
        let dir = Dir::new();
        let c = cache(&dir, &clock(), u64::MAX);
        let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
        assert!(l.resolved.is_empty());
        let w = l
            .warnings
            .iter()
            .find(|w| w.code == WARN_INVALID_RESPONSE)
            .unwrap();
        assert!(
            w.message.starts_with("bskg response rejected"),
            "{}",
            w.message
        );
        assert_eq!(l.failure.unwrap().split(';').count(), 2);
    }
}

#[test]
fn oversize_response_is_rejected() {
    let fake = route(|_| Err(TransportError::TooLarge), osv_handler);
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert!(l.warnings.iter().any(|w| w.code == WARN_INVALID_RESPONSE));
    assert_eq!(l.resolved["pkg:npm/a@1"].source, Source::Osv);
}

#[test]
fn bskg_pages_are_followed_and_withdrawn_records_dropped() {
    let fake = route(
        |r| {
            let q = &queries(r)[0];
            let (advs, next) = match q.get("page_token") {
                None => (vec![advisory("A-1")], json!("t2")),
                Some(t) => {
                    assert_eq!(t, "t2");
                    let mut w = advisory("A-2");
                    w["withdrawn"] = json!("2024-01-01T00:00:00Z");
                    (vec![advisory("A-3"), w], Value::Null)
                }
            };
            ok(
                &json!({"schema": 1, "results": [{"purl": q["purl"], "status": "ok",
                "advisories": advs, "next_page_token": next}]}),
            )
        },
        osv_handler,
    );
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    let ids: Vec<_> = l.resolved["pkg:npm/a@1"]
        .advisories
        .iter()
        .map(|r| r.osv.id.clone())
        .collect();
    assert_eq!(ids, ["A-1", "A-3"]);
    assert_eq!(fake.count("bskg.test"), 2);
}

#[test]
fn bskg_extras_keep_absent_as_absent() {
    let fake = route(
        |r| {
            let q = &queries(r)[0];
            let mut a = advisory("A-1");
            a["bskg"] = json!({"cvss": {"score": 9.8, "vector": "CVSS:3.1/AV:N"}, "kev": true});
            ok(
                &json!({"schema": 1, "results": [{"purl": q["purl"], "status": "ok", "advisories": [a]}]}),
            )
        },
        osv_handler,
    );
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    let b = l.resolved["pkg:npm/a@1"].advisories[0]
        .bskg
        .clone()
        .unwrap();
    assert_eq!(b.kev, Some(true));
    assert_eq!(b.epss, None);
}

#[test]
fn osv_needs_every_id_and_drops_withdrawn() {
    let fake = Fake::new(|r| {
        if r.url.ends_with("/v1/querybatch") {
            let results: Vec<Value> = queries(r)
                .iter()
                .map(|q| {
                    let p = q["package"]["purl"].as_str().unwrap();
                    if p.contains("half") {
                        json!({"vulns": [{"id": "GOOD-1"}, {"id": "BROKEN-1"}]})
                    } else {
                        json!({"vulns": [{"id": "GOOD-1"}, {"id": "GONE-1"}]})
                    }
                })
                .collect();
            ok(&json!({"results": results}))
        } else if r.url.ends_with("/GOOD-1") {
            ok(&advisory("GOOD-1"))
        } else if r.url.ends_with("/GONE-1") {
            let mut a = advisory("GONE-1");
            a["withdrawn"] = json!("2024-01-01T00:00:00Z");
            ok(&a)
        } else {
            status(500)
        }
    });
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = ClientConfig::default();
    let l = VulnClient::new(&config, &fake, c.advisories())
        .lookup(["pkg:npm/half@1", "pkg:npm/full@1"]);
    assert_eq!(l.unresolved, vec!["pkg:npm/half@1"]);
    let full = &l.resolved["pkg:npm/full@1"];
    assert_eq!(full.advisories.len(), 1);
    assert_eq!(full.advisories[0].osv.id, "GOOD-1");
    // each distinct id is fetched once
    assert_eq!(fake.count("/v1/vulns/GOOD-1"), 1);
    assert!(l.failure.is_some());
}

#[test]
fn osv_ids_with_path_characters_are_rejected() {
    let fake = Fake::new(|r| {
        if r.url.ends_with("/v1/querybatch") {
            ok(&json!({"results": [{"vulns": [{"id": "../../admin"}]}]}))
        } else {
            status(500)
        }
    });
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = ClientConfig::default();
    let l = VulnClient::new(&config, &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(l.unresolved.len(), 1);
    assert_eq!(fake.requests().len(), 1);
}

#[test]
fn no_key_or_url_means_osv_only_and_no_osv_fallback_means_unresolved() {
    let fake = Fake::new(osv_handler);
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = ClientConfig::default();
    let l = VulnClient::new(&config, &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(l.resolved["pkg:npm/a@1"].source, Source::Osv);
    assert!(
        fake.requests()
            .iter()
            .all(|r| r.header("authorization").is_none())
    );

    let fake = route(|_| status(503), osv_handler);
    let c2 = cache(&Dir::new(), &clock(), u64::MAX);
    let config = ClientConfig {
        osv_fallback: false,
        ..cfg()
    };
    let l = VulnClient::new(&config, &fake, c2.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(fake.count("osv"), 0);
    assert_eq!(l.unresolved, vec!["pkg:npm/a@1"]);
    assert!(l.failure.is_none());
    assert!(l.warnings.iter().any(|w| w.code == WARN_UNRESOLVED));
}

#[test]
fn key_is_never_sent_over_plain_http_to_a_remote_host() {
    let fake = Fake::new(osv_handler);
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = ClientConfig {
        bskg_url: Some("http://bskg.example/v1".into()),
        ..cfg()
    };
    let l = VulnClient::new(&config, &fake, c.advisories()).lookup(["pkg:npm/a@1"]);
    assert_eq!(l.resolved["pkg:npm/a@1"].source, Source::Osv);
    assert!(
        fake.requests()
            .iter()
            .all(|r| r.header("authorization").is_none())
    );
}

#[test]
fn fresh_cache_entries_skip_the_network_and_stale_ones_are_not_used() {
    let fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let clk = clock();
    let c = cache(&dir, &clk, u64::MAX);
    let config = cfg();
    let client = VulnClient::new(&config, &fake, c.advisories());
    let input = ["pkg:npm/xa@1", "pkg:npm/yb@1"];
    let first = client.lookup(input);
    assert!(first.resolved.values().all(|r| !r.from_cache));
    assert_eq!(fake.requests().len(), 1);

    clk.advance(Duration::from_secs(23 * 3600));
    let second = client.lookup(input);
    assert_eq!(fake.requests().len(), 1, "fresh: no request");
    assert!(second.resolved.values().all(|r| r.from_cache));
    assert_eq!(second.resolved["pkg:npm/xa@1"].advisories.len(), 1);
    assert!(
        second.resolved["pkg:npm/yb@1"].advisories.is_empty(),
        "negative entry cached"
    );

    clk.advance(Duration::from_secs(2 * 3600));
    let third = client.lookup(input);
    assert_eq!(fake.requests().len(), 2, "expired: refetched");
    assert!(third.resolved.values().all(|r| !r.from_cache));
}

#[test]
fn offline_uses_only_fresh_entries_and_makes_no_call() {
    let fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let clk = clock();
    let c = cache(&dir, &clk, u64::MAX);
    VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/xa@1"]);
    let before = fake.requests().len();
    let offline = ClientConfig {
        offline: true,
        ..cfg()
    };
    let client = VulnClient::new(&offline, &fake, c.advisories());

    let l = client.lookup(["pkg:npm/xa@1", "pkg:npm/zz@1"]);
    assert_eq!(l.resolved.len(), 1);
    assert_eq!(l.unresolved, vec!["pkg:npm/zz@1"]);
    let w = l
        .warnings
        .iter()
        .find(|w| w.code == WARN_UNRESOLVED)
        .unwrap();
    assert!(w.message.starts_with("1 purl(s)"));

    clk.advance(Duration::from_secs(25 * 3600));
    let l = client.lookup(["pkg:npm/xa@1"]);
    assert!(l.resolved.is_empty(), "stale entry unused offline");
    assert_eq!(fake.requests().len(), before, "no network call offline");
}

#[test]
fn corrupt_cache_entry_is_refetched() {
    let fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let clk = clock();
    let c = cache(&dir, &clk, u64::MAX);
    VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/xa@1"]);
    for e in walk(dir.path()) {
        if e.to_string_lossy().contains("advisories")
            && e.extension().is_some_and(|x| x == "json")
            && !e.ends_with("index.json")
        {
            std::fs::write(e, b"garbage").unwrap();
        }
    }
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["pkg:npm/xa@1"]);
    assert!(!l.resolved["pkg:npm/xa@1"].from_cache);
    assert_eq!(fake.requests().len(), 2);
    assert!(!c.take_warnings().is_empty());
}

fn walk(p: &Path) -> Vec<PathBuf> {
    let mut v = Vec::new();
    for e in std::fs::read_dir(p).into_iter().flatten().flatten() {
        let path = e.path();
        if path.is_dir() {
            v.extend(walk(&path))
        } else {
            v.push(path)
        }
    }
    v
}

#[test]
fn disabled_cache_is_neither_read_nor_written() {
    let fake = route(bskg_all_ok, osv_handler);
    let c = Cache::disabled();
    let config = cfg();
    let client = VulnClient::new(&config, &fake, c.advisories());
    client.lookup(["pkg:npm/xa@1"]);
    client.lookup(["pkg:npm/xa@1"]);
    assert_eq!(fake.requests().len(), 2);
}

#[test]
fn cache_stays_within_its_bound_and_evicts_least_recently_used() {
    let fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let clk = clock();
    let max = 3000;
    let c = cache(&dir, &clk, max);
    let config = cfg();
    let client = VulnClient::new(&config, &fake, c.advisories());
    for i in 0..30 {
        clk.advance(Duration::from_secs(1));
        client.lookup([format!("pkg:npm/p{i:02}a@1")]);
        assert!(c.advisories().total_bytes() <= max);
    }
    let before = fake.requests().len();
    client.lookup(["pkg:npm/p29a@1"]);
    assert_eq!(fake.requests().len(), before, "newest entry survives");
    client.lookup(["pkg:npm/p00a@1"]);
    assert_eq!(
        fake.requests().len(),
        before + 1,
        "oldest entry was evicted"
    );
}

#[test]
fn unusable_purls_are_reported_not_sent() {
    let fake = route(bskg_all_ok, osv_handler);
    let c = Cache::disabled();
    let l = VulnClient::new(&cfg(), &fake, c.advisories()).lookup(["/home/me/app", "pkg:npm/xa@1"]);
    assert_eq!(l.unresolved, vec!["/home/me/app"]);
    assert!(
        fake.requests()
            .iter()
            .all(|r| !String::from_utf8_lossy(&r.body).contains("/home"))
    );
}

#[test]
fn records_round_trip_through_the_cache_unchanged() {
    let fake = route(
        |r| {
            let q = &queries(r)[0];
            let mut a = advisory("A-1");
            a["summary"] = json!("s");
            a["severity"] = json!([{"type": "CVSS_V3", "score": "CVSS:3.1/AV:N"}]);
            a["bskg"] = json!({"epss": {"score": 0.5, "percentile": 0.9}});
            ok(
                &json!({"schema": 1, "results": [{"purl": q["purl"], "status": "ok", "advisories": [a]}]}),
            )
        },
        osv_handler,
    );
    let dir = Dir::new();
    let c = cache(&dir, &clock(), u64::MAX);
    let config = cfg();
    let client = VulnClient::new(&config, &fake, c.advisories());
    let a: Vec<Record> = client.lookup(["pkg:npm/a@1"]).resolved["pkg:npm/a@1"]
        .advisories
        .clone();
    let b = client.lookup(["pkg:npm/a@1"]);
    assert!(b.resolved["pkg:npm/a@1"].from_cache);
    assert_eq!(b.resolved["pkg:npm/a@1"].advisories, a);
}

mod props {
    use std::collections::{BTreeMap, BTreeSet, VecDeque};

    use proptest::prelude::*;

    use super::*;

    #[derive(Debug, Clone, Copy)]
    enum Fail {
        Http(u16),
        Timeout,
        Schema,
        Oversize,
    }

    fn fail() -> impl Strategy<Value = Fail> {
        prop_oneof![
            prop::sample::select(vec![429u16, 500, 503]).prop_map(Fail::Http),
            Just(Fail::Timeout),
            Just(Fail::Schema),
            Just(Fail::Oversize),
        ]
    }

    fn failed(f: Fail) -> Result<HttpResponse, TransportError> {
        match f {
            Fail::Http(c) => status(c),
            Fail::Timeout => Err(TransportError::Timeout),
            Fail::Schema => ok(&json!({ "unexpected": true })),
            Fail::Oversize => Err(TransportError::TooLarge),
        }
    }

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Status {
        Ok,
        NotCovered,
        Error,
    }

    /// Index `i` of a generated purl `pkg:npm/q<i>@1.0.0`.
    fn index(purl: &str) -> usize {
        purl.trim_start_matches("pkg:npm/q")
            .split('@')
            .next()
            .unwrap()
            .parse()
            .unwrap()
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(128))]

        // Feature: bellu-scan, Property 39: Source fallback resolution
        /// **Validates: Requirements 14.5, 14.7, 14.8, 14.9, 14.18, 14.19, 14.21**
        ///
        /// A purl is resolved by BSKG when BSKG answered it with `ok`, else by
        /// OSV when OSV answered and the fallback is on, else it is
        /// unresolved; `failure` names both sources iff some purl failed on
        /// both. Batch outcomes: success (per-purl ok, not_covered, error),
        /// 429/5xx, timeout, schema-invalid, oversize. Engine statuses are
        /// checked in `tests/engine.rs`.
        #[test]
        fn source_fallback_resolution(
            statuses in prop::collection::vec(
                prop::sample::select(vec![Status::Ok, Status::NotCovered, Status::Error]),
                1..6,
            ),
            bskg_fail in prop::option::of(fail()),
            osv_fail in prop::option::of(fail()),
            osv_vulns in prop::collection::vec(any::<bool>(), 6),
            fallback in any::<bool>(),
        ) {
            let input: Vec<String> =
                (0..statuses.len()).map(|i| format!("pkg:npm/q{i}@1.0.0")).collect();
            let st = statuses.clone();
            let vulns = osv_vulns.clone();
            let fake = Fake::new(move |r| {
                if r.url.contains("bskg.test") {
                    if let Some(f) = bskg_fail {
                        return failed(f);
                    }
                    let results: Vec<Value> = queries(r)
                        .iter()
                        .map(|q| {
                            let p = q["purl"].as_str().unwrap();
                            let s = match st[index(p)] {
                                Status::Ok => "ok",
                                Status::NotCovered => "not_covered",
                                Status::Error => "error",
                            };
                            json!({ "purl": p, "status": s, "advisories": [] })
                        })
                        .collect();
                    ok(&json!({ "schema": 1, "results": results }))
                } else if r.url.ends_with("/v1/querybatch") {
                    if let Some(f) = osv_fail {
                        return failed(f);
                    }
                    let results: Vec<Value> = queries(r)
                        .iter()
                        .map(|q| {
                            let p = q["package"]["purl"].as_str().unwrap();
                            if vulns[index(p)] {
                                json!({ "vulns": [{ "id": "GHSA-9" }] })
                            } else {
                                json!({ "vulns": [] })
                            }
                        })
                        .collect();
                    ok(&json!({ "results": results }))
                } else if r.url.ends_with("/v1/vulns/GHSA-9") {
                    ok(&advisory("GHSA-9"))
                } else {
                    status(404)
                }
            });
            let dir = Dir::new();
            let c = cache(&dir, &clock(), u64::MAX);
            let config = ClientConfig { osv_fallback: fallback, ..cfg() };
            let l = VulnClient::new(&config, &fake, c.advisories()).lookup(&input);

            let osv_ok = fallback && osv_fail.is_none();
            let mut unresolved = Vec::new();
            for (i, p) in input.iter().enumerate() {
                if bskg_fail.is_none() && statuses[i] == Status::Ok {
                    prop_assert_eq!(l.resolved.get(p).map(|r| r.source), Some(Source::Bskg));
                } else if osv_ok {
                    let r = l.resolved.get(p);
                    prop_assert_eq!(r.map(|r| r.source), Some(Source::Osv));
                    prop_assert_eq!(r.unwrap().advisories.len(), usize::from(osv_vulns[i]));
                } else {
                    prop_assert!(!l.resolved.contains_key(p));
                    unresolved.push(p.clone());
                }
            }
            let mut got = l.unresolved.clone();
            got.sort();
            prop_assert_eq!(&got, &unresolved);
            prop_assert_eq!(l.failure.is_some(), fallback && !unresolved.is_empty());
            if let Some(f) = &l.failure {
                prop_assert!(f.starts_with("bskg: ") && f.contains("; osv: "), "{}", f);
            }
            if !fallback {
                prop_assert_eq!(fake.count("/v1/querybatch"), 0);
            }
        }
    }

    #[derive(Debug, Clone)]
    enum Op {
        /// Look up the purls whose bit is set, online or offline.
        Lookup(u8, bool),
        Advance(u64),
    }

    fn op() -> impl Strategy<Value = Op> {
        const H: u64 = 3600;
        prop_oneof![
            3 => (1u8..32, any::<bool>()).prop_map(|(m, off)| Op::Lookup(m, off)),
            1 => prop::sample::select(vec![0, H, 23 * H, 24 * H - 1, 24 * H, 25 * H])
                .prop_map(Op::Advance),
        ]
    }

    /// Purls named in a request body (BSKG or OSV shape).
    fn sent(req: &HttpRequest) -> Vec<String> {
        let Ok(v) = serde_json::from_slice::<Value>(&req.body) else {
            return Vec::new();
        };
        v["queries"]
            .as_array()
            .into_iter()
            .flatten()
            .filter_map(|q| {
                q["purl"]
                    .as_str()
                    .or(q["package"]["purl"].as_str())
                    .map(str::to_owned)
            })
            .collect()
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(64))]

        // Feature: bellu-scan, Property 40: Advisory_Cache freshness, offline, and LRU bound
        /// **Validates: Requirements 14.11, 14.12, 14.14, 14.17**
        ///
        /// A purl with an entry younger than the TTL (24 h) is never sent;
        /// offline, nothing is sent and every purl without a fresh entry is
        /// unresolved.
        #[test]
        fn advisory_cache_freshness_and_offline(ops in prop::collection::vec(op(), 1..25)) {
            let pool: Vec<String> = (0..5).map(|i| format!("pkg:npm/f{i}@1")).collect();
            let fake = route(bskg_all_ok, osv_handler);
            let dir = Dir::new();
            let clk = clock();
            let c = cache(&dir, &clk, u64::MAX);
            let online = cfg();
            let offline = ClientConfig { offline: true, ..cfg() };
            let ttl = 24 * 3600;
            let mut now = 0u64;
            let mut fetched: BTreeMap<String, u64> = BTreeMap::new();
            for op in &ops {
                match op {
                    Op::Advance(s) => {
                        now += s;
                        clk.advance(Duration::from_secs(*s));
                    }
                    Op::Lookup(mask, is_offline) => {
                        let want: Vec<String> = pool
                            .iter()
                            .enumerate()
                            .filter(|(i, _)| mask >> i & 1 == 1)
                            .map(|(_, p)| p.clone())
                            .collect();
                        let fresh: BTreeSet<String> = want
                            .iter()
                            .filter(|p| fetched.get(*p).is_some_and(|at| now - at < ttl))
                            .cloned()
                            .collect();
                        let before = fake.requests().len();
                        let config = if *is_offline { &offline } else { &online };
                        let l = VulnClient::new(config, &fake, c.advisories()).lookup(&want);
                        let new_reqs: Vec<HttpRequest> = fake.requests()[before..].to_vec();
                        for p in &want {
                            let r = l.resolved.get(p);
                            if fresh.contains(p) {
                                prop_assert_eq!(r.map(|r| r.from_cache), Some(true), "{} fresh", p);
                            } else if *is_offline {
                                prop_assert!(r.is_none(), "{} stale or missing, offline", p);
                            } else {
                                prop_assert_eq!(r.map(|r| r.from_cache), Some(false), "{} refetched", p);
                            }
                        }
                        if *is_offline {
                            prop_assert!(new_reqs.is_empty(), "request made offline");
                            let mut unresolved = l.unresolved.clone();
                            unresolved.sort();
                            let expect: Vec<String> =
                                want.iter().filter(|p| !fresh.contains(*p)).cloned().collect();
                            prop_assert_eq!(unresolved, expect);
                        } else {
                            for r in &new_reqs {
                                for p in sent(r) {
                                    prop_assert!(!fresh.contains(&p), "fresh {} sent", p);
                                }
                            }
                            prop_assert_eq!(new_reqs.is_empty(), fresh.len() == want.len());
                            for p in &want {
                                if !fresh.contains(p) {
                                    fetched.insert(p.clone(), now);
                                }
                            }
                        }
                    }
                }
            }
        }

        // Feature: bellu-scan, Property 40: Advisory_Cache freshness, offline, and LRU bound
        /// **Validates: Requirements 14.13**
        ///
        /// With room for `k` equal-size entries, the cache never grows past
        /// its bound and the entries it evicts are the least recently used:
        /// a lookup refetches exactly the purls an LRU list of size `k`
        /// would no longer hold.
        #[test]
        fn advisory_cache_lru_bound(
            k in 1usize..4,
            seq in prop::collection::vec(0usize..6, 1..25),
        ) {
            let pool: Vec<String> = (0..6).map(|i| format!("pkg:npm/l{i}@1")).collect();
            let fake = route(bskg_all_ok, osv_handler);
            let config = cfg();
            // Size of one entry, measured on a scratch cache.
            let size = {
                let d = Dir::new();
                let c = cache(&d, &clock(), u64::MAX);
                VulnClient::new(&config, &fake, c.advisories()).lookup([&pool[0]]);
                c.advisories().total_bytes()
            };
            prop_assert!(size > 0);
            let max = size * k as u64 + size / 2;
            let dir = Dir::new();
            let clk = clock();
            let c = cache(&dir, &clk, max);
            let client = VulnClient::new(&config, &fake, c.advisories());
            let mut lru: VecDeque<usize> = VecDeque::new();
            for i in seq {
                clk.advance(Duration::from_secs(1));
                let before = fake.requests().len();
                let l = client.lookup([&pool[i]]);
                let new = fake.requests().len() - before;
                if let Some(pos) = lru.iter().position(|x| *x == i) {
                    prop_assert_eq!(new, 0, "{} should still be cached: {:?}", i, lru);
                    prop_assert!(l.resolved[&pool[i]].from_cache);
                    lru.remove(pos);
                } else {
                    prop_assert_eq!(new, 1, "{} should have been evicted: {:?}", i, lru);
                    if lru.len() == k {
                        lru.pop_front();
                    }
                }
                lru.push_back(i);
                prop_assert!(c.advisories().total_bytes() <= max);
            }
        }
    }
}

#[test]
fn serve_stale_is_opt_in_online_only_and_keeps_the_failure() {
    let ok_fake = route(bskg_all_ok, osv_handler);
    let dir = Dir::new();
    let clk = clock();
    let c = cache(&dir, &clk, u64::MAX);
    VulnClient::new(&cfg(), &ok_fake, c.advisories()).lookup(["pkg:npm/xa@1"]);
    clk.advance(Duration::from_secs(25 * 3600));
    let down = Fake::new(|_| status(503));
    // Default: an expired entry is never used.
    let l = VulnClient::new(&cfg(), &down, c.advisories()).lookup(["pkg:npm/xa@1"]);
    assert_eq!(l.unresolved, vec!["pkg:npm/xa@1"]);
    assert!(l.warnings.iter().all(|w| w.code != WARN_STALE_CACHE));
    // Opt-in: used, flagged, warned; the sources still count as failed.
    let stale = ClientConfig {
        serve_stale: true,
        ..cfg()
    };
    let l = VulnClient::new(&stale, &down, c.advisories()).lookup(["pkg:npm/xa@1", "pkg:npm/zz@1"]);
    let r = &l.resolved["pkg:npm/xa@1"];
    assert!(r.stale && r.from_cache);
    assert_eq!(r.advisories.len(), 1);
    assert_eq!(l.unresolved, vec!["pkg:npm/zz@1"]);
    assert!(l.failure.is_some());
    assert!(l.warnings.iter().any(|w| w.code == WARN_STALE_CACHE));
    // Offline keeps Req 14.17: only unexpired entries, even when opted in.
    let offline = ClientConfig {
        offline: true,
        ..stale
    };
    let l = VulnClient::new(&offline, &down, c.advisories()).lookup(["pkg:npm/xa@1"]);
    assert_eq!(l.unresolved, vec!["pkg:npm/xa@1"]);
    assert!(l.resolved.is_empty());
}
