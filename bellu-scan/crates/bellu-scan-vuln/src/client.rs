//! The advisory lookup: Advisory_Cache, then BSKG, then OSV (Req 14).
//!
//! Only query purls leave the machine (Req 14.6). The BSKG key goes in the
//! `Authorization` header of BSKG requests, never to OSV, never in a URL, a
//! warning or a debug print (Req 14.3). Every response is untrusted: it is
//! size capped, parsed into strict structs, validated and sanitized, and a
//! response that fails any step is discarded whole (Req 14.18, 14.19).
//!
//! Source resolution per purl (design, "Vuln_Engine"): a BSKG result with
//! status `ok` resolves the purl, including zero advisories. `not_covered`,
//! `error`, a failed chunk or a missing purl leaves it for OSV. A purl is
//! resolved by OSV only when its result and every one of its advisory ids
//! were fetched. A stale cache entry is never used by default, online or
//! offline. With the opt-in `vuln.serve_stale`, an online run uses the
//! expired entry of a purl no source answered for, with a warning; offline
//! runs keep using only unexpired entries (Req 14.17).
use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::sync::Mutex;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_cache::AdvisoryCache;
use bellu_scan_finding::Warning;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::purl::query_purl;
use crate::record::Record;
use crate::transport::{
    HttpRequest, HttpResponse, MAX_RESPONSE_BYTES, Method, Transport, TransportError,
};

/// Purls per request, for BSKG and OSV (Req 14.1, 14.7).
pub const BATCH_SIZE: usize = 1000;
/// Request timeout (Req 14.1, 14.7).
pub const REQUEST_TIMEOUT: Duration = Duration::from_secs(20);
/// Chunks in flight at once.
pub const CHUNK_CONCURRENCY: usize = 4;
/// `GET /v1/vulns/{id}` requests in flight at once.
pub const DETAIL_CONCURRENCY: usize = 8;
const MAX_PAGES: usize = 100;
const MAX_PAGE_ADVISORIES: usize = 500;
const MAX_TOKEN: usize = 4096;

/// Warning codes.
pub const WARN_INVALID_RESPONSE: &str = "vuln_invalid_response";
pub const WARN_UNRESOLVED: &str = "vuln_unresolved_purls";
pub const WARN_INVALID_PURL: &str = "vuln_invalid_purl";
pub const WARN_BSKG_UNAVAILABLE: &str = "vuln_bskg_unavailable";
pub const WARN_STALE_CACHE: &str = "vuln_stale_cache";

/// The BSKG API key. Its `Debug` prints `****`.
#[derive(Clone, PartialEq, Eq)]
pub struct ApiKey(String);

impl ApiKey {
    pub fn new(key: impl Into<String>) -> Self {
        ApiKey(key.into())
    }
}

impl fmt::Debug for ApiKey {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("ApiKey(****)")
    }
}

/// Client settings; the caller maps `vuln.*`, `--offline` and
/// `--no-osv-fallback` onto them.
#[derive(Clone, Debug)]
pub struct ClientConfig {
    /// `vuln.bskg_url`, for example `https://bskg.example/v1`.
    pub bskg_url: Option<String>,
    pub bskg_key: Option<ApiKey>,
    /// Base URL of the OSV API.
    pub osv_url: String,
    /// `vuln.osv_fallback` (false with `--no-osv-fallback`).
    pub osv_fallback: bool,
    /// `--offline` or `BELLU_SCAN_OFFLINE`: no network call at all.
    pub offline: bool,
    /// `vuln.serve_stale` (default off): online, a purl no source answered
    /// for is served from its expired Advisory_Cache entry.
    pub serve_stale: bool,
    pub user_agent: String,
}

impl Default for ClientConfig {
    fn default() -> Self {
        ClientConfig {
            bskg_url: None,
            bskg_key: None,
            osv_url: "https://api.osv.dev".to_owned(),
            osv_fallback: true,
            offline: false,
            serve_stale: false,
            user_agent: format!("bellu-scan/{}", env!("CARGO_PKG_VERSION")),
        }
    }
}

/// The source that answered for a purl.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Source {
    Bskg,
    Osv,
}

impl Source {
    pub fn as_str(self) -> &'static str {
        match self {
            Source::Bskg => "bskg",
            Source::Osv => "osv",
        }
    }
}

/// The advisories of one resolved purl. Empty means "no known advisory".
#[derive(Clone, Debug, PartialEq)]
pub struct Resolved {
    pub source: Source,
    pub advisories: Vec<Record>,
    pub from_cache: bool,
    /// Served from an expired cache entry (`vuln.serve_stale`).
    pub stale: bool,
}

/// The result of one lookup.
#[derive(Clone, Debug, Default)]
pub struct Lookup {
    /// Query purl → advisories.
    pub resolved: BTreeMap<String, Resolved>,
    /// Query purls (or unparseable inputs) no source answered for.
    pub unresolved: Vec<String>,
    pub warnings: Vec<Warning>,
    /// Set when both sources failed for some purl: `bskg: <e1>; osv: <e2>`
    /// (Req 14.9). The engine status is `failed` with this reason.
    pub failure: Option<String>,
}

struct SourceErr {
    /// A response that failed validation or the size cap (warning needed).
    invalid: bool,
    msg: String,
}

impl SourceErr {
    fn failed(msg: impl Into<String>) -> Self {
        SourceErr {
            invalid: false,
            msg: msg.into(),
        }
    }
    fn invalid(msg: impl Into<String>) -> Self {
        SourceErr {
            invalid: true,
            msg: msg.into(),
        }
    }
}

/// Runs `f` over `items` on up to `n` threads and returns results in order.
fn par_map<T: Sync, R: Send>(items: &[T], n: usize, f: impl Fn(&T) -> R + Sync) -> Vec<R> {
    let next = AtomicUsize::new(0);
    let slots: Mutex<Vec<Option<R>>> = Mutex::new(items.iter().map(|_| None).collect());
    std::thread::scope(|s| {
        for _ in 0..n.min(items.len()) {
            s.spawn(|| {
                loop {
                    let i = next.fetch_add(1, Ordering::Relaxed);
                    let Some(item) = items.get(i) else { break };
                    let r = f(item);
                    slots.lock().unwrap_or_else(|e| e.into_inner())[i] = Some(r);
                }
            });
        }
    });
    slots
        .into_inner()
        .unwrap_or_else(|e| e.into_inner())
        .into_iter()
        .flatten()
        .collect()
}

#[derive(Deserialize)]
struct BskgResponse {
    schema: u32,
    results: Vec<BskgResult>,
}

#[derive(Deserialize)]
#[serde(rename_all = "snake_case")]
enum BskgStatus {
    Ok,
    NotCovered,
    Error,
}

#[derive(Deserialize)]
struct BskgResult {
    purl: String,
    status: BskgStatus,
    #[serde(default)]
    advisories: Vec<Record>,
    #[serde(default)]
    next_page_token: Option<String>,
}

#[derive(Deserialize)]
struct OsvBatch {
    results: Vec<OsvResult>,
}

#[derive(Deserialize, Default)]
#[serde(default)]
struct OsvResult {
    vulns: Vec<OsvVulnRef>,
    next_page_token: Option<String>,
}

#[derive(Deserialize)]
struct OsvVulnRef {
    id: String,
}

fn valid_token(t: &str) -> bool {
    !t.is_empty() && t.len() <= MAX_TOKEN && !t.chars().any(char::is_control)
}

fn valid_osv_id(id: &str) -> bool {
    !id.is_empty()
        && id.len() <= 256
        && id
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'_' | b':' | b'-'))
}

/// BSKG may be reached over TLS, or in the clear only on this machine.
fn endpoint_ok(url: &str) -> bool {
    if url.starts_with("https://") {
        return true;
    }
    let Some(rest) = url.strip_prefix("http://") else {
        return false;
    };
    let host = rest.split('/').next().unwrap_or("");
    let host = if host.starts_with('[') {
        host.split(']').next().map_or("", |h| &h[1..])
    } else {
        host.split(':').next().unwrap_or("")
    };
    matches!(host, "localhost" | "127.0.0.1" | "::1")
}

/// Looks purls up in the cache, BSKG and OSV.
pub struct VulnClient<'a> {
    cfg: &'a ClientConfig,
    transport: &'a dyn Transport,
    cache: &'a AdvisoryCache,
}

impl<'a> VulnClient<'a> {
    pub fn new(
        cfg: &'a ClientConfig,
        transport: &'a dyn Transport,
        cache: &'a AdvisoryCache,
    ) -> Self {
        VulnClient {
            cfg,
            transport,
            cache,
        }
    }

    /// Resolves the purls of the scan's packages. Never fails: whatever no
    /// source answered for is in [`Lookup::unresolved`].
    pub fn lookup<I>(&self, purls: I) -> Lookup
    where
        I: IntoIterator,
        I::Item: AsRef<str>,
    {
        let mut out = Lookup::default();
        let mut queries = BTreeSet::new();
        let mut bad = BTreeSet::new();
        for p in purls {
            match query_purl(p.as_ref()) {
                Some(q) => {
                    queries.insert(q);
                }
                None => {
                    bad.insert(p.as_ref().to_owned());
                }
            }
        }
        if !bad.is_empty() {
            out.warnings.push(Warning::new(
                WARN_INVALID_PURL,
                format!(
                    "{} package(s) have no usable purl and were skipped",
                    bad.len()
                ),
            ));
            out.unresolved.extend(bad);
        }

        // Fresh cache entries answer without a network request (Req 14.14).
        let mut pending = Vec::new();
        for q in queries {
            match self.cache.get::<Record>(&q) {
                Some(hit) => {
                    let source = if hit.source == "bskg" {
                        Source::Bskg
                    } else {
                        Source::Osv
                    };
                    out.resolved.insert(
                        q,
                        Resolved {
                            source,
                            advisories: hit.advisories,
                            from_cache: true,
                            stale: false,
                        },
                    );
                }
                None => pending.push(q),
            }
        }
        if pending.is_empty() {
            return out;
        }
        if self.cfg.offline {
            return self.finish(
                out,
                pending,
                "offline: only fresh cache entries are used",
                None,
            );
        }

        let mut invalid: BTreeSet<String> = BTreeSet::new();
        let mut bskg_notes: BTreeSet<String> = BTreeSet::new();
        match self.bskg_endpoint() {
            Ok((url, key)) => {
                pending =
                    self.run_bskg(&url, key, pending, &mut out, &mut bskg_notes, &mut invalid);
            }
            Err(why) => {
                bskg_notes.insert(why.clone());
                out.warnings.push(Warning::new(
                    WARN_BSKG_UNAVAILABLE,
                    format!("BSKG not used: {why}"),
                ));
            }
        }
        let mut osv_notes: BTreeSet<String> = BTreeSet::new();
        if !pending.is_empty() && self.cfg.osv_fallback {
            pending = self.run_osv(pending, &mut out, &mut osv_notes, &mut invalid);
        }
        for m in invalid {
            out.warnings.push(Warning::new(WARN_INVALID_RESPONSE, m));
        }
        let failure = (self.cfg.osv_fallback && !pending.is_empty()).then(|| {
            let join = |s: &BTreeSet<String>| {
                if s.is_empty() {
                    "no data".to_owned()
                } else {
                    s.iter().cloned().collect::<Vec<_>>().join(", ")
                }
            };
            format!("bskg: {}; osv: {}", join(&bskg_notes), join(&osv_notes))
        });
        let why = if self.cfg.osv_fallback {
            "no source answered"
        } else {
            "BSKG did not resolve them and the OSV fallback is off"
        };
        let pending = self.serve_stale(&mut out, pending);
        self.finish(out, pending, why, failure)
    }

    /// Resolves what it can of `pending` from expired cache entries when
    /// `vuln.serve_stale` is on; returns the rest. Never used offline. The
    /// engine status is left as the sources made it (Req 14.9).
    fn serve_stale(&self, out: &mut Lookup, pending: Vec<String>) -> Vec<String> {
        if !self.cfg.serve_stale || self.cfg.offline || pending.is_empty() {
            return pending;
        }
        let mut left = Vec::new();
        let mut served = 0_usize;
        for q in pending {
            match self.cache.get_stale::<Record>(&q) {
                Some(hit) => {
                    let source = if hit.source == "bskg" {
                        Source::Bskg
                    } else {
                        Source::Osv
                    };
                    out.resolved.insert(
                        q,
                        Resolved {
                            source,
                            advisories: hit.advisories,
                            from_cache: true,
                            stale: true,
                        },
                    );
                    served += 1;
                }
                None => left.push(q),
            }
        }
        if served > 0 {
            out.warnings.push(Warning::new(
                WARN_STALE_CACHE,
                format!(
                    "{served} purl(s) matched against expired cache entries (vuln.serve_stale); results may be out of date"
                ),
            ));
        }
        left
    }

    fn finish(
        &self,
        mut out: Lookup,
        pending: Vec<String>,
        why: &str,
        failure: Option<String>,
    ) -> Lookup {
        if !pending.is_empty() {
            out.warnings.push(Warning::new(
                WARN_UNRESOLVED,
                format!("{} purl(s) unresolved: {why}", pending.len()),
            ));
            out.unresolved.extend(pending);
        }
        out.failure = failure;
        out
    }

    fn bskg_endpoint(&self) -> Result<(String, &ApiKey), String> {
        let (Some(url), Some(key)) = (&self.cfg.bskg_url, &self.cfg.bskg_key) else {
            return Err("not configured".to_owned());
        };
        let url = url.trim().trim_end_matches('/');
        if url.is_empty() || key.0.is_empty() {
            return Err("not configured".to_owned());
        }
        if !endpoint_ok(url) {
            return Err("url must be https".to_owned());
        }
        if key.0.chars().any(|c| c.is_control() || c == ' ') {
            return Err("key is not a valid header value".to_owned());
        }
        Ok((format!("{url}/advisories/batch"), key))
    }

    fn request(
        &self,
        method: Method,
        url: String,
        body: Vec<u8>,
        key: Option<&ApiKey>,
    ) -> HttpRequest {
        let mut headers = vec![
            ("User-Agent".to_owned(), self.cfg.user_agent.clone()),
            ("Accept".to_owned(), "application/json".to_owned()),
        ];
        if method == Method::Post {
            headers.push(("Content-Type".to_owned(), "application/json".to_owned()));
        }
        if let Some(k) = key {
            headers.push(("Authorization".to_owned(), format!("Bearer {}", k.0)));
        }
        HttpRequest {
            method,
            url,
            headers,
            body,
            timeout: REQUEST_TIMEOUT,
        }
    }

    fn call(&self, req: &HttpRequest) -> Result<Vec<u8>, SourceErr> {
        match self.transport.send(req) {
            Ok(HttpResponse { status: 200, body }) => {
                if body.len() > MAX_RESPONSE_BYTES {
                    Err(SourceErr::invalid("response over 32 MB"))
                } else {
                    Ok(body)
                }
            }
            Ok(r) => Err(SourceErr::failed(format!("http {}", r.status))),
            Err(TransportError::TooLarge) => Err(SourceErr::invalid("response over 32 MB")),
            Err(e) => Err(SourceErr::failed(e.to_string())),
        }
    }

    // ---- BSKG ---------------------------------------------------------

    fn run_bskg(
        &self,
        url: &str,
        key: &ApiKey,
        pending: Vec<String>,
        out: &mut Lookup,
        notes: &mut BTreeSet<String>,
        invalid: &mut BTreeSet<String>,
    ) -> Vec<String> {
        let chunks: Vec<&[String]> = pending.chunks(BATCH_SIZE).collect();
        let results = par_map(&chunks, CHUNK_CONCURRENCY, |c| self.bskg_chunk(url, key, c));
        let mut left = Vec::new();
        for (chunk, (ok, errs)) in chunks.iter().zip(results) {
            for e in errs {
                if e.invalid {
                    invalid.insert(format!("bskg response rejected: {}", e.msg));
                }
                notes.insert(e.msg);
            }
            for p in *chunk {
                match ok.get(p) {
                    Some(records) => {
                        self.cache.put(p, Source::Bskg.as_str(), records);
                        out.resolved.insert(
                            p.clone(),
                            Resolved {
                                source: Source::Bskg,
                                advisories: records.clone(),
                                from_cache: false,
                                stale: false,
                            },
                        );
                    }
                    None => left.push(p.clone()),
                }
            }
        }
        left
    }

    /// Queries one chunk, following page tokens. Returns the purls that
    /// BSKG answered with status `ok`, and the errors seen.
    fn bskg_chunk(
        &self,
        url: &str,
        key: &ApiKey,
        chunk: &[String],
    ) -> (BTreeMap<String, Vec<Record>>, Vec<SourceErr>) {
        let mut acc: BTreeMap<String, Vec<Record>> = BTreeMap::new();
        let mut errs = Vec::new();
        let mut round: Vec<(&str, Option<String>)> =
            chunk.iter().map(|p| (p.as_str(), None)).collect();
        let mut pages = 0;
        while !round.is_empty() {
            pages += 1;
            let step = if pages > MAX_PAGES {
                Err(SourceErr::failed("too many result pages"))
            } else {
                self.bskg_round(url, key, &round)
            };
            let results = match step {
                Ok(r) => r,
                Err(e) => {
                    for (p, _) in &round {
                        acc.remove(*p);
                    }
                    errs.push(e);
                    break;
                }
            };
            let mut next = Vec::new();
            for ((purl, _), res) in round.iter().zip(results) {
                match res.status {
                    BskgStatus::Ok => {
                        acc.entry((*purl).to_owned())
                            .or_default()
                            .extend(res.advisories);
                        if let Some(t) = res.next_page_token {
                            next.push((*purl, Some(t)));
                        }
                    }
                    BskgStatus::NotCovered | BskgStatus::Error => {
                        acc.remove(*purl);
                    }
                }
            }
            round = next;
        }
        for records in acc.values_mut() {
            records.retain(|r| r.osv.withdrawn.is_none());
        }
        (acc, errs)
    }

    fn bskg_round(
        &self,
        url: &str,
        key: &ApiKey,
        round: &[(&str, Option<String>)],
    ) -> Result<Vec<BskgResult>, SourceErr> {
        let queries: Vec<Value> = round
            .iter()
            .map(|(p, t)| match t {
                Some(t) => json!({"purl": p, "page_token": t}),
                None => json!({"purl": p}),
            })
            .collect();
        let body = serde_json::to_vec(&json!({ "queries": queries }))
            .map_err(|e| SourceErr::failed(e.to_string()))?;
        let req = self.request(Method::Post, url.to_owned(), body, Some(key));
        let bytes = self.call(&req)?;
        let resp: BskgResponse = serde_json::from_slice(&bytes)
            .map_err(|e| SourceErr::invalid(format!("schema: {}", e.classify_name())))?;
        if resp.schema != 1 {
            return Err(SourceErr::invalid(format!(
                "unknown schema {}",
                resp.schema
            )));
        }
        if resp.results.len() != round.len() {
            return Err(SourceErr::invalid("result count differs from request"));
        }
        let mut results = resp.results;
        for ((purl, _), r) in round.iter().zip(&mut results) {
            if r.purl != *purl {
                return Err(SourceErr::invalid(
                    "result order or purl differs from request",
                ));
            }
            if r.advisories.len() > MAX_PAGE_ADVISORIES {
                return Err(SourceErr::invalid("too many advisories in one page"));
            }
            if r.next_page_token
                .as_deref()
                .is_some_and(|t| !valid_token(t))
            {
                return Err(SourceErr::invalid("bad page token"));
            }
            for a in &mut r.advisories {
                a.validate().map_err(SourceErr::invalid)?;
                a.sanitize();
            }
        }
        Ok(results)
    }

    // ---- OSV ----------------------------------------------------------

    fn run_osv(
        &self,
        pending: Vec<String>,
        out: &mut Lookup,
        notes: &mut BTreeSet<String>,
        invalid: &mut BTreeSet<String>,
    ) -> Vec<String> {
        let base = self.cfg.osv_url.trim_end_matches('/');
        let chunks: Vec<&[String]> = pending.chunks(BATCH_SIZE).collect();
        let answers = par_map(&chunks, CHUNK_CONCURRENCY, |c| self.osv_chunk(base, c));
        let mut ids_of: BTreeMap<String, Vec<String>> = BTreeMap::new();
        for (ids, errs) in answers {
            ids_of.extend(ids);
            for e in errs {
                if e.invalid {
                    invalid.insert(format!("osv response rejected: {}", e.msg));
                }
                notes.insert(e.msg);
            }
        }
        let distinct: Vec<String> = ids_of
            .values()
            .flatten()
            .cloned()
            .collect::<BTreeSet<_>>()
            .into_iter()
            .collect();
        let fetched = par_map(&distinct, DETAIL_CONCURRENCY, |id| {
            self.osv_detail(base, id)
        });
        let mut details: BTreeMap<&str, Record> = BTreeMap::new();
        for (id, r) in distinct.iter().zip(fetched) {
            match r {
                Ok(rec) => {
                    details.insert(id.as_str(), rec);
                }
                Err(e) => {
                    if e.invalid {
                        invalid.insert(format!("osv response rejected: {}", e.msg));
                    }
                    notes.insert(e.msg);
                }
            }
        }
        let mut left = Vec::new();
        for p in pending {
            let Some(ids) = ids_of.get(&p) else {
                left.push(p);
                continue;
            };
            let records: Option<Vec<Record>> = ids
                .iter()
                .map(|id| details.get(id.as_str()).cloned())
                .collect();
            match records {
                Some(mut records) => {
                    records.retain(|r| r.osv.withdrawn.is_none());
                    self.cache.put(&p, Source::Osv.as_str(), &records);
                    out.resolved.insert(
                        p,
                        Resolved {
                            source: Source::Osv,
                            advisories: records,
                            from_cache: false,
                            stale: false,
                        },
                    );
                }
                None => left.push(p),
            }
        }
        left
    }

    /// `querybatch` for one chunk with page tokens. Returns purl → ids for
    /// the purls whose result is complete.
    fn osv_chunk(
        &self,
        base: &str,
        chunk: &[String],
    ) -> (BTreeMap<String, Vec<String>>, Vec<SourceErr>) {
        let url = format!("{base}/v1/querybatch");
        let mut acc: BTreeMap<String, Vec<String>> = BTreeMap::new();
        let mut errs = Vec::new();
        let mut round: Vec<(&str, Option<String>)> =
            chunk.iter().map(|p| (p.as_str(), None)).collect();
        let mut pages = 0;
        while !round.is_empty() {
            pages += 1;
            let step = if pages > MAX_PAGES {
                Err(SourceErr::failed("too many result pages"))
            } else {
                self.osv_round(&url, &round)
            };
            let results = match step {
                Ok(r) => r,
                Err(e) => {
                    for (p, _) in &round {
                        acc.remove(*p);
                    }
                    errs.push(e);
                    break;
                }
            };
            let mut next = Vec::new();
            for ((purl, _), res) in round.iter().zip(results) {
                let ids = acc.entry((*purl).to_owned()).or_default();
                ids.extend(res.vulns.into_iter().map(|v| v.id));
                if let Some(t) = res.next_page_token {
                    next.push((*purl, Some(t)));
                }
            }
            round = next;
        }
        for ids in acc.values_mut() {
            ids.sort();
            ids.dedup();
        }
        (acc, errs)
    }

    fn osv_round(
        &self,
        url: &str,
        round: &[(&str, Option<String>)],
    ) -> Result<Vec<OsvResult>, SourceErr> {
        let queries: Vec<Value> = round
            .iter()
            .map(|(p, t)| match t {
                Some(t) => json!({"package": {"purl": p}, "page_token": t}),
                None => json!({"package": {"purl": p}}),
            })
            .collect();
        let body = serde_json::to_vec(&json!({ "queries": queries }))
            .map_err(|e| SourceErr::failed(e.to_string()))?;
        let bytes = self.call(&self.request(Method::Post, url.to_owned(), body, None))?;
        let resp: OsvBatch = serde_json::from_slice(&bytes)
            .map_err(|e| SourceErr::invalid(format!("schema: {}", e.classify_name())))?;
        if resp.results.len() != round.len() {
            return Err(SourceErr::invalid("result count differs from request"));
        }
        for r in &resp.results {
            if r.vulns.iter().any(|v| !valid_osv_id(&v.id)) {
                return Err(SourceErr::invalid("bad advisory id"));
            }
            if r.next_page_token
                .as_deref()
                .is_some_and(|t| !valid_token(t))
            {
                return Err(SourceErr::invalid("bad page token"));
            }
        }
        Ok(resp.results)
    }

    fn osv_detail(&self, base: &str, id: &str) -> Result<Record, SourceErr> {
        let url = format!("{base}/v1/vulns/{id}");
        let bytes = self.call(&self.request(Method::Get, url, Vec::new(), None))?;
        let mut rec: Record = serde_json::from_slice(&bytes)
            .map_err(|e| SourceErr::invalid(format!("schema: {}", e.classify_name())))?;
        rec.validate().map_err(SourceErr::invalid)?;
        if rec.osv.id != id {
            return Err(SourceErr::invalid("record id differs from request"));
        }
        rec.sanitize();
        Ok(rec)
    }
}

/// A short, value-free description of a JSON error (the full text can echo
/// response content).
trait ClassifyName {
    fn classify_name(&self) -> &'static str;
}

impl ClassifyName for serde_json::Error {
    fn classify_name(&self) -> &'static str {
        match self.classify() {
            serde_json::error::Category::Io => "io",
            serde_json::error::Category::Syntax => "not valid json",
            serde_json::error::Category::Data => "unexpected shape",
            serde_json::error::Category::Eof => "truncated",
        }
    }
}
