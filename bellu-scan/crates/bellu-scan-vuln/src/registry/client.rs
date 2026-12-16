//! The registry client: pull one image into an OCI layout archive, and list
//! the tags of a repository (task 21.48).
//!
//! Protocol: the OCI distribution API (`/v2/<repo>/manifests/<ref>`,
//! `/v2/<repo>/blobs/<digest>`, `/v2/<repo>/tags/list`). Authentication: none
//! at first; on `401` the `WWW-Authenticate` challenge decides: `Bearer`
//! (token endpoint named by the challenge, with Basic credentials when there
//! are any; this is the Docker Hub flow) or `Basic`. Every manifest, config
//! and layer is checked against its sha256 digest while it is read; a
//! mismatch ends the pull. Redirects (blobs usually redirect to a CDN) are
//! followed up to 5 times, and the `Authorization` header is sent only to the
//! authority the request started at.
use std::cell::RefCell;
use std::collections::HashSet;
use std::fmt;
use std::fs::File;
use std::io::{self, BufWriter, Write};
use std::path::{Path, PathBuf};
use std::time::Duration;

use bellu_scan_core::image::Reference;
use bellu_scan_core::image::tarwrite;
use serde_json::Value;
use sha2::{Digest as _, Sha256};

use super::creds::Credentials;
use crate::https::{HttpsTransport, Streamed};
use crate::transport::{HttpRequest, Method, TransportError};

/// Largest manifest, index or config document.
const MAX_DOC: u64 = 8 * 1024 * 1024;
/// Redirects followed per request.
const MAX_REDIRECTS: usize = 5;
/// Levels of image index followed.
const MAX_INDEX_DEPTH: usize = 4;
/// Pages and tags read when listing tags.
const MAX_TAG_PAGES: usize = 20;
const MAX_TAGS: usize = 50_000;
const USER_AGENT: &str = "bellu-scan";
const ACCEPT_MANIFESTS: &str = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json";

/// An operating system and architecture (and optionally a variant).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Platform {
    pub os: String,
    pub arch: String,
    pub variant: Option<String>,
}

impl Platform {
    /// `os/arch[/variant]`, for example `linux/arm64/v8`.
    pub fn parse(text: &str) -> Result<Platform, String> {
        let part_ok = |s: &str| {
            !s.is_empty()
                && s.len() <= 32
                && s.bytes()
                    .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
        };
        let parts: Vec<&str> = text.split('/').collect();
        match parts.as_slice() {
            [os, arch] if part_ok(os) && part_ok(arch) => Ok(Platform {
                os: (*os).to_owned(),
                arch: (*arch).to_owned(),
                variant: None,
            }),
            [os, arch, v] if part_ok(os) && part_ok(arch) && part_ok(v) => Ok(Platform {
                os: (*os).to_owned(),
                arch: (*arch).to_owned(),
                variant: Some((*v).to_owned()),
            }),
            _ => Err(format!(
                "invalid platform `{text}`: expected os/arch or os/arch/variant"
            )),
        }
    }

    /// `linux` and the architecture of this build.
    pub fn host() -> Platform {
        let arch = match std::env::consts::ARCH {
            "x86_64" => "amd64",
            "aarch64" => "arm64",
            "x86" => "386",
            other => other,
        };
        Platform {
            os: "linux".to_owned(),
            arch: arch.to_owned(),
            variant: None,
        }
    }
}

impl fmt::Display for Platform {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}/{}", self.os, self.arch)?;
        if let Some(v) = &self.variant {
            write!(f, "/{v}")?;
        }
        Ok(())
    }
}

/// Settings of one pull or tag listing.
#[derive(Debug, Clone)]
pub struct RegistryOptions {
    /// `--offline`: no request is made; every call fails with
    /// [`RegistryError::Offline`].
    pub offline: bool,
    pub platform: Platform,
    /// Registries (`host[:port]`) that may be reached over plain HTTP. Plain
    /// HTTP never carries credentials.
    pub insecure: Vec<String>,
    pub credentials: Option<Credentials>,
    /// `BELLU_SCAN_PROXY_UNIX`: https goes through a CONNECT tunnel on it.
    pub proxy_unix: Option<PathBuf>,
    /// Bytes of layer blobs, all layers together.
    pub max_bytes: u64,
    pub max_layers: usize,
    /// Deadline of one request (a layer download is one request).
    pub timeout: Duration,
}

impl RegistryOptions {
    pub fn new() -> Self {
        RegistryOptions {
            offline: false,
            platform: Platform::host(),
            insecure: Vec::new(),
            credentials: None,
            proxy_unix: None,
            max_bytes: 4 * 1024 * 1024 * 1024,
            max_layers: 256,
            timeout: Duration::from_secs(30 * 60),
        }
    }
}

impl Default for RegistryOptions {
    fn default() -> Self {
        Self::new()
    }
}

/// What was verified, for a digest mismatch message.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum BlobKind {
    Manifest,
    Config,
    Layer,
}

/// Why a pull or listing failed. No variant holds a credential or token.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RegistryError {
    /// `--offline` or `BELLU_SCAN_OFFLINE`.
    Offline,
    /// Connection, TLS, timeout, or an HTTP status that is not handled below.
    Network(String),
    /// `401` or `403`, or a token could not be obtained.
    Auth(String),
    /// `404`.
    NotFound(String),
    /// A manifest or index this client does not read.
    Unsupported(String),
    /// A document is malformed.
    Invalid(String),
    /// The bytes do not match their digest (or the announced size).
    Digest {
        kind: BlobKind,
        digest: String,
        reason: String,
    },
    /// A bound was exceeded.
    Limit(String),
    /// The local archive could not be written.
    Io(String),
}

impl fmt::Display for RegistryError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            RegistryError::Offline => {
                f.write_str("offline: pulling an image from a registry needs the network")
            }
            RegistryError::Network(m)
            | RegistryError::Auth(m)
            | RegistryError::NotFound(m)
            | RegistryError::Unsupported(m)
            | RegistryError::Invalid(m)
            | RegistryError::Limit(m)
            | RegistryError::Io(m) => f.write_str(m),
            RegistryError::Digest {
                kind,
                digest,
                reason,
            } => {
                let what = match kind {
                    BlobKind::Manifest => "image manifest",
                    BlobKind::Config => "image config",
                    BlobKind::Layer => "image layer",
                };
                write!(f, "corrupt {what} {digest}: {reason}")
            }
        }
    }
}

impl std::error::Error for RegistryError {}

fn net(e: TransportError) -> RegistryError {
    match e {
        TransportError::TooLarge => {
            RegistryError::Limit("the response body is larger than allowed".to_owned())
        }
        other => RegistryError::Network(other.to_string()),
    }
}

/// The result of a pull.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Pulled {
    /// Digest of the image manifest that was selected.
    pub manifest_digest: String,
    /// Layers written, in image order.
    pub layers: usize,
    /// Layer bytes downloaded.
    pub bytes: u64,
}

fn sha256_digest(data: &[u8]) -> String {
    format!("sha256:{}", hex(&Sha256::digest(data)))
}

fn hex(b: &[u8]) -> String {
    b.iter().map(|x| format!("{x:02x}")).collect()
}

fn sha256_hex(digest: &str) -> Option<&str> {
    let h = digest.strip_prefix("sha256:")?;
    (h.len() == 64
        && h.bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b)))
    .then_some(h)
}

/// A writer that hashes and counts what passes through.
struct HashWriter<W: Write> {
    inner: W,
    hash: Sha256,
    count: u64,
}

impl<W: Write> Write for HashWriter<W> {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        let n = self.inner.write(buf)?;
        self.hash.update(&buf[..n]);
        self.count += n as u64;
        Ok(n)
    }
    fn flush(&mut self) -> io::Result<()> {
        self.inner.flush()
    }
}

fn authority(url: &str) -> &str {
    let rest = url.split_once("://").map_or(url, |(_, r)| r);
    rest.split(['/', '?']).next().unwrap_or(rest)
}

fn scheme(url: &str) -> &str {
    url.split_once("://").map_or("", |(s, _)| s)
}

/// Resolves a `Location` or `Link` target against the URL it came from.
fn resolve(base: &str, loc: &str) -> Option<String> {
    if loc.starts_with("https://") || loc.starts_with("http://") {
        return Some(loc.to_owned());
    }
    if loc.starts_with('/') && !loc.starts_with("//") {
        return Some(format!("{}://{}{loc}", scheme(base), authority(base)));
    }
    None
}

fn pct(s: &str) -> String {
    let mut out = String::new();
    for b in s.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b'~') {
            out.push(b as char);
        } else {
            out.push_str(&format!("%{b:02X}"));
        }
    }
    out
}

/// The parameters of a `WWW-Authenticate` challenge.
#[derive(Debug, PartialEq, Eq)]
struct Challenge {
    scheme: String,
    params: Vec<(String, String)>,
}

impl Challenge {
    fn parse(h: &str) -> Option<Challenge> {
        let h = h.trim();
        let (scheme, rest) = h.split_once(' ').unwrap_or((h, ""));
        let mut params = Vec::new();
        let b = rest.as_bytes();
        let mut i = 0;
        while i < b.len() {
            while i < b.len() && (b[i] == b' ' || b[i] == b',') {
                i += 1;
            }
            let ks = i;
            while i < b.len() && b[i] != b'=' && b[i] != b',' {
                i += 1;
            }
            if i >= b.len() || b[i] != b'=' {
                break;
            }
            let key = rest[ks..i].trim().to_ascii_lowercase();
            i += 1;
            let val = if i < b.len() && b[i] == b'"' {
                i += 1;
                let vs = i;
                while i < b.len() && b[i] != b'"' {
                    i += 1;
                }
                let v = &rest[vs..i.min(b.len())];
                i += 1;
                v.to_owned()
            } else {
                let vs = i;
                while i < b.len() && b[i] != b',' {
                    i += 1;
                }
                rest[vs..i].trim().to_owned()
            };
            params.push((key, val));
        }
        (!scheme.is_empty()).then(|| Challenge {
            scheme: scheme.to_ascii_lowercase(),
            params,
        })
    }

    fn get(&self, k: &str) -> Option<&str> {
        self.params
            .iter()
            .find(|(n, _)| n == k)
            .map(|(_, v)| v.as_str())
    }
}

/// One conversation with one registry.
struct Session<'a> {
    transport: HttpsTransport,
    opts: &'a RegistryOptions,
    /// `http` or `https`.
    scheme: &'static str,
    host: String,
    repo: String,
    /// The current `Authorization` value for the registry's own authority.
    auth: RefCell<Option<String>>,
}

impl<'a> Session<'a> {
    fn new(reference: &Reference, opts: &'a RegistryOptions) -> Result<Session<'a>, RegistryError> {
        if opts.offline {
            return Err(RegistryError::Offline);
        }
        let insecure = opts
            .insecure
            .iter()
            .any(|h| h.eq_ignore_ascii_case(&reference.registry));
        Ok(Session {
            transport: HttpsTransport::new(opts.proxy_unix.clone()),
            opts,
            scheme: if insecure { "http" } else { "https" },
            host: reference.api_host().to_owned(),
            repo: reference.repository.clone(),
            auth: RefCell::new(None),
        })
    }

    fn base(&self) -> String {
        format!("{}://{}", self.scheme, self.host)
    }

    /// May a request go to `url`? https always; http only to an insecure
    /// registry authority.
    fn url_allowed(&self, url: &str) -> bool {
        match scheme(url) {
            "https" => true,
            "http" => self
                .opts
                .insecure
                .iter()
                .any(|h| h.eq_ignore_ascii_case(authority(url))),
            _ => false,
        }
    }

    fn request(&self, url: &str, accept: Option<&str>, auth: Option<&str>) -> HttpRequest {
        let mut headers = vec![("User-Agent".to_owned(), USER_AGENT.to_owned())];
        if let Some(a) = accept {
            headers.push(("Accept".to_owned(), a.to_owned()));
        }
        if let Some(a) = auth {
            headers.push(("Authorization".to_owned(), a.to_owned()));
        }
        HttpRequest {
            method: Method::Get,
            url: url.to_owned(),
            headers,
            body: Vec::new(),
            timeout: self.opts.timeout,
        }
    }

    /// GET `url` (an absolute URL on the registry), following redirects and
    /// answering one authentication challenge. A 2xx body goes to `sink`.
    fn get(
        &self,
        url: &str,
        accept: Option<&str>,
        sink: &mut dyn Write,
        max: u64,
    ) -> Result<Streamed, RegistryError> {
        let home = authority(url).to_owned();
        let mut url = url.to_owned();
        let mut challenged = false;
        let mut redirects = 0;
        loop {
            // The credential goes only to the authority the request began at.
            let auth = (authority(&url) == home)
                .then(|| self.auth.borrow().clone())
                .flatten();
            let res = self
                .transport
                .fetch(&self.request(&url, accept, auth.as_deref()), sink, max)
                .map_err(net)?;
            match res.status {
                200..=299 => return Ok(res),
                301 | 302 | 303 | 307 | 308 => {
                    redirects += 1;
                    if redirects > MAX_REDIRECTS {
                        return Err(RegistryError::Network("too many redirects".to_owned()));
                    }
                    let next = res
                        .header("location")
                        .and_then(|l| resolve(&url, l))
                        .filter(|n| self.url_allowed(n))
                        .ok_or_else(|| {
                            RegistryError::Network(
                                "the registry redirected to a location that is not allowed"
                                    .to_owned(),
                            )
                        })?;
                    url = next;
                }
                401 if !challenged && authority(&url) == home => {
                    challenged = true;
                    let header = res.header("www-authenticate").unwrap_or("").to_owned();
                    self.authenticate(&header)?;
                }
                401 => {
                    return Err(RegistryError::Auth(format!(
                        "the registry refused the request (HTTP 401){}",
                        if self.opts.credentials.is_none() {
                            "; no credentials were configured"
                        } else {
                            "; the credentials were not accepted"
                        }
                    )));
                }
                403 => {
                    return Err(RegistryError::Auth(
                        "the registry denied access (HTTP 403)".to_owned(),
                    ));
                }
                404 => {
                    return Err(RegistryError::NotFound(
                        "not found in the registry (HTTP 404)".to_owned(),
                    ));
                }
                s => {
                    return Err(RegistryError::Network(format!(
                        "the registry answered with HTTP {s}"
                    )));
                }
            }
        }
    }

    /// Obtains the `Authorization` value the challenge asks for.
    fn authenticate(&self, header: &str) -> Result<(), RegistryError> {
        let ch = Challenge::parse(header).ok_or_else(|| {
            RegistryError::Auth("the registry demands authentication but sent no challenge".into())
        })?;
        // Credentials never travel over plain HTTP.
        let creds = self
            .opts
            .credentials
            .as_ref()
            .filter(|_| self.scheme == "https");
        match ch.scheme.as_str() {
            "basic" => {
                let c = creds.ok_or_else(|| {
                    RegistryError::Auth(
                        "the registry demands a user name and password and none is available over https"
                            .to_owned(),
                    )
                })?;
                *self.auth.borrow_mut() = Some(c.basic_header());
                Ok(())
            }
            "bearer" => {
                let realm = ch.get("realm").ok_or_else(|| {
                    RegistryError::Auth("the bearer challenge has no realm".to_owned())
                })?;
                if !self.url_allowed(realm) || resolve(realm, realm).is_none() {
                    return Err(RegistryError::Auth(
                        "the token service named by the registry is not allowed".to_owned(),
                    ));
                }
                let scope = ch
                    .get("scope")
                    .map(str::to_owned)
                    .unwrap_or_else(|| format!("repository:{}:pull", self.repo));
                let mut url = format!("{realm}{}", if realm.contains('?') { '&' } else { '?' });
                if let Some(s) = ch.get("service") {
                    url.push_str(&format!("service={}&", pct(s)));
                }
                url.push_str(&format!("scope={}", pct(&scope)));
                let basic = creds.map(Credentials::basic_header);
                let mut body = Vec::new();
                let res = self
                    .transport
                    .fetch(
                        &self.request(&url, Some("application/json"), basic.as_deref()),
                        &mut body,
                        1024 * 1024,
                    )
                    .map_err(net)?;
                if !(200..300).contains(&res.status) {
                    return Err(RegistryError::Auth(format!(
                        "the token service refused the request (HTTP {}){}",
                        res.status,
                        if creds.is_none() {
                            "; no credentials were configured"
                        } else {
                            ""
                        }
                    )));
                }
                let v: Value = serde_json::from_slice(&body).map_err(|_| {
                    RegistryError::Auth("the token service answer is not valid JSON".to_owned())
                })?;
                let token = v["token"]
                    .as_str()
                    .or_else(|| v["access_token"].as_str())
                    .filter(|t| !t.is_empty() && !t.chars().any(|c| c.is_control() || c == ' '))
                    .ok_or_else(|| {
                        RegistryError::Auth("the token service answer has no token".to_owned())
                    })?;
                *self.auth.borrow_mut() = Some(format!("Bearer {token}"));
                Ok(())
            }
            other => Err(RegistryError::Auth(format!(
                "unsupported authentication scheme `{}`",
                other.chars().take(20).collect::<String>()
            ))),
        }
    }

    fn manifest_url(&self, reference: &str) -> String {
        format!("{}/v2/{}/manifests/{reference}", self.base(), self.repo)
    }

    fn blob_url(&self, digest: &str) -> String {
        format!("{}/v2/{}/blobs/{digest}", self.base(), self.repo)
    }

    /// A small document, checked against `digest` when one is given.
    fn document(
        &self,
        url: &str,
        accept: Option<&str>,
        digest: Option<&str>,
        kind: BlobKind,
    ) -> Result<(Vec<u8>, Streamed), RegistryError> {
        let mut body = Vec::new();
        let res = self.get(url, accept, &mut body, MAX_DOC)?;
        let got = sha256_digest(&body);
        if let Some(want) = digest
            && want != got
        {
            return Err(RegistryError::Digest {
                kind,
                digest: want.to_owned(),
                reason: format!("the content has digest {got}"),
            });
        }
        Ok((body, res))
    }
}

fn describe_platform(d: &Value) -> Option<String> {
    let p = &d["platform"];
    let (os, arch) = (p["os"].as_str()?, p["architecture"].as_str()?);
    Some(match p["variant"].as_str() {
        Some(v) => format!("{os}/{arch}/{v}"),
        None => format!("{os}/{arch}"),
    })
}

fn select<'a>(list: &'a [Value], want: &Platform) -> Result<&'a Value, RegistryError> {
    let usable: Vec<&Value> = list
        .iter()
        .filter(|d| {
            d["annotations"]["vnd.docker.reference.type"].is_null()
                && describe_platform(d).is_some_and(|p| p != "unknown/unknown")
        })
        .collect();
    usable
        .iter()
        .find(|d| {
            let p = &d["platform"];
            p["os"].as_str() == Some(want.os.as_str())
                && p["architecture"].as_str() == Some(want.arch.as_str())
                && want
                    .variant
                    .as_deref()
                    .is_none_or(|v| p["variant"].as_str() == Some(v))
        })
        .copied()
        .ok_or_else(|| {
            let mut have: Vec<String> =
                usable.iter().filter_map(|d| describe_platform(d)).collect();
            have.truncate(20);
            RegistryError::Unsupported(format!(
                "the image has no manifest for {want}; available: {}",
                if have.is_empty() {
                    "none".to_owned()
                } else {
                    have.join(", ")
                }
            ))
        })
}

fn descriptor(d: &Value, what: &str) -> Result<(String, u64), RegistryError> {
    let digest = d["digest"]
        .as_str()
        .ok_or_else(|| RegistryError::Invalid(format!("{what} has no digest")))?;
    if sha256_hex(digest).is_none() {
        return Err(RegistryError::Unsupported(format!(
            "{what} uses a digest that is not sha256; it cannot be verified"
        )));
    }
    let size = d["size"]
        .as_u64()
        .ok_or_else(|| RegistryError::Invalid(format!("{what} has no size")))?;
    Ok((digest.to_owned(), size))
}

/// Downloads the image `reference` (the manifest for `opts.platform` when it
/// is a multi-platform image) into `dest`, a new file, as an OCI image layout
/// tar archive. `dest` is removed on failure.
pub fn pull(
    reference: &Reference,
    opts: &RegistryOptions,
    dest: &Path,
) -> Result<Pulled, RegistryError> {
    let result = pull_inner(reference, opts, dest);
    if result.is_err() {
        let _ = std::fs::remove_file(dest);
    }
    result
}

fn pull_inner(
    reference: &Reference,
    opts: &RegistryOptions,
    dest: &Path,
) -> Result<Pulled, RegistryError> {
    let s = Session::new(reference, opts)?;
    // 1. The manifest, through index levels, to one image manifest.
    let first = reference.digest.as_deref();
    if let Some(d) = first
        && sha256_hex(d).is_none()
    {
        return Err(RegistryError::Unsupported(
            "the image digest is not sha256; it cannot be verified".to_owned(),
        ));
    }
    let (mut body, mut res) = s.document(
        &s.manifest_url(reference.manifest_ref()),
        Some(ACCEPT_MANIFESTS),
        first,
        BlobKind::Manifest,
    )?;
    let mut digest = sha256_digest(&body);
    let mut node: Value;
    let mut depth = 0;
    loop {
        node = serde_json::from_slice(&body)
            .map_err(|_| RegistryError::Invalid("the manifest is not valid JSON".to_owned()))?;
        if node["fsLayers"].is_array() || node["schemaVersion"].as_u64() == Some(1) {
            return Err(RegistryError::Unsupported(
                "the image uses the Docker schema 1 manifest, which is not supported".to_owned(),
            ));
        }
        let Some(list) = node["manifests"].as_array() else {
            break;
        };
        depth += 1;
        if depth > MAX_INDEX_DEPTH {
            return Err(RegistryError::Unsupported(
                "the image index is nested too deeply".to_owned(),
            ));
        }
        let chosen = select(list, &opts.platform)?;
        let (child, _) = descriptor(chosen, "an index entry")?;
        (body, res) = s.document(
            &s.manifest_url(&child),
            Some(ACCEPT_MANIFESTS),
            Some(&child),
            BlobKind::Manifest,
        )?;
        digest = child;
    }
    let media = node["mediaType"]
        .as_str()
        .map(str::to_owned)
        .or_else(|| res.header("content-type").map(str::to_owned))
        .filter(|m| m.len() < 128 && m.bytes().all(|b| (0x21..0x7f).contains(&b)))
        .unwrap_or_else(|| "application/vnd.oci.image.manifest.v1+json".to_owned());
    // 2. The config and the layer list, with the bounds.
    let (cfg_digest, cfg_size) = descriptor(&node["config"], "the image config")?;
    if cfg_size > MAX_DOC {
        return Err(RegistryError::Limit(
            "the image config is too large".to_owned(),
        ));
    }
    let layers = node["layers"]
        .as_array()
        .filter(|l| !l.is_empty())
        .ok_or_else(|| RegistryError::Invalid("the manifest lists no layers".to_owned()))?;
    if layers.len() > opts.max_layers {
        return Err(RegistryError::Limit(format!(
            "the image has {} layers; the limit is {}",
            layers.len(),
            opts.max_layers
        )));
    }
    let mut descs = Vec::new();
    let mut total = 0u64;
    for l in layers {
        let (d, n) = descriptor(l, "a layer")?;
        total = total.saturating_add(n);
        descs.push((d, n));
    }
    if total > opts.max_bytes {
        return Err(RegistryError::Limit(format!(
            "the layers have {total} bytes; the limit is {}",
            opts.max_bytes
        )));
    }
    let (cfg, _) = s.document(
        &s.blob_url(&cfg_digest),
        None,
        Some(&cfg_digest),
        BlobKind::Config,
    )?;
    // 3. The archive: layout files first, then each layer streamed.
    let io =
        |e: io::Error| RegistryError::Io(format!("cannot write the image archive: {}", e.kind()));
    let file = open_new(dest).map_err(io)?;
    let mut w = BufWriter::with_capacity(256 * 1024, file);
    let put = |w: &mut BufWriter<File>, name: &str, data: &[u8]| -> io::Result<()> {
        w.write_all(&tarwrite::header(name, data.len() as u64)?)?;
        w.write_all(data)?;
        w.write_all(&vec![0u8; tarwrite::padding(data.len() as u64)])
    };
    put(&mut w, "oci-layout", br#"{"imageLayoutVersion":"1.0.0"}"#).map_err(io)?;
    let index = serde_json::json!({
        "schemaVersion": 2,
        "manifests": [{
            "mediaType": media,
            "digest": digest,
            "size": body.len(),
            "annotations": {"org.opencontainers.image.ref.name": reference.to_string()},
        }],
    });
    put(&mut w, "index.json", index.to_string().as_bytes()).map_err(io)?;
    let blob_name = |d: &str| format!("blobs/sha256/{}", sha256_hex(d).unwrap_or_default());
    put(&mut w, &blob_name(&digest), &body).map_err(io)?;
    put(&mut w, &blob_name(&cfg_digest), &cfg).map_err(io)?;
    let mut seen: HashSet<String> = HashSet::new();
    seen.insert(digest.clone());
    seen.insert(cfg_digest.clone());
    let mut bytes = 0u64;
    for (d, size) in &descs {
        if !seen.insert(d.clone()) {
            continue;
        }
        w.write_all(&tarwrite::header(&blob_name(d), *size).map_err(io)?)
            .map_err(io)?;
        let mut hw = HashWriter {
            inner: &mut w,
            hash: Sha256::new(),
            count: 0,
        };
        let bad = |reason: String| RegistryError::Digest {
            kind: BlobKind::Layer,
            digest: d.clone(),
            reason,
        };
        match s.get(&s.blob_url(d), None, &mut hw, *size) {
            Ok(_) => {}
            // A body that is longer or shorter than the manifest says is a
            // damaged layer, not a network failure.
            Err(RegistryError::Limit(_)) => {
                return Err(bad(format!(
                    "the registry sent more than the {size} bytes the manifest lists"
                )));
            }
            Err(RegistryError::Network(m)) if m.contains("shorter than") => {
                return Err(bad(format!(
                    "the registry sent fewer than the {size} bytes the manifest lists"
                )));
            }
            Err(e) => return Err(e),
        }
        let (count, got) = (hw.count, format!("sha256:{}", hex(&hw.hash.finalize())));
        if count != *size {
            return Err(bad(format!(
                "the layer has {count} bytes, the manifest lists {size}"
            )));
        }
        if got != *d {
            return Err(bad(format!("the content has digest {got}")));
        }
        w.write_all(&vec![0u8; tarwrite::padding(*size)])
            .map_err(io)?;
        bytes += size;
    }
    w.write_all(&tarwrite::END).map_err(io)?;
    w.flush().map_err(io)?;
    Ok(Pulled {
        manifest_digest: digest,
        layers: descs.len(),
        bytes,
    })
}

fn open_new(path: &Path) -> io::Result<File> {
    let mut o = std::fs::OpenOptions::new();
    o.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        o.mode(0o600);
    }
    o.open(path)
}

/// The tags of the repository of `reference`, at most 50,000.
pub fn list_tags(
    reference: &Reference,
    opts: &RegistryOptions,
) -> Result<Vec<String>, RegistryError> {
    let s = Session::new(reference, opts)?;
    let mut url = format!("{}/v2/{}/tags/list?n=1000", s.base(), s.repo);
    let mut tags = Vec::new();
    for _ in 0..MAX_TAG_PAGES {
        let mut body = Vec::new();
        let res = s.get(&url, Some("application/json"), &mut body, 4 * 1024 * 1024)?;
        let v: Value = serde_json::from_slice(&body)
            .map_err(|_| RegistryError::Invalid("the tag list is not valid JSON".to_owned()))?;
        for t in v["tags"].as_array().into_iter().flatten() {
            if let Some(t) = t.as_str()
                && bellu_scan_core::image::reference::is_valid_tag(t)
            {
                tags.push(t.to_owned());
            }
        }
        if tags.len() > MAX_TAGS {
            tags.truncate(MAX_TAGS);
            break;
        }
        // `Link: <next url>; rel="next"`
        let next = res
            .header("link")
            .filter(|l| l.contains("rel=\"next\""))
            .and_then(|l| l.split('>').next()?.strip_prefix('<'))
            .and_then(|l| resolve(&url, l))
            .filter(|n| authority(n) == authority(&url) && s.url_allowed(n));
        match next {
            Some(n) => url = n,
            None => break,
        }
    }
    Ok(tags)
}

#[cfg(test)]
mod unit {
    use super::*;

    #[test]
    fn challenge_parsing() {
        let c = Challenge::parse(
            r#"Bearer realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:library/nginx:pull""#,
        )
        .unwrap();
        assert_eq!(c.scheme, "bearer");
        assert_eq!(c.get("realm"), Some("https://auth.docker.io/token"));
        assert_eq!(c.get("service"), Some("registry.docker.io"));
        assert_eq!(c.get("scope"), Some("repository:library/nginx:pull"));
        let c = Challenge::parse(r#"Basic realm="x""#).unwrap();
        assert_eq!(c.scheme, "basic");
    }

    #[test]
    fn urls_and_platforms() {
        assert_eq!(authority("https://a.b:5000/x?y"), "a.b:5000");
        assert_eq!(
            resolve("https://a.b/v2/x", "/next?a=b").as_deref(),
            Some("https://a.b/next?a=b")
        );
        assert_eq!(resolve("https://a.b/", "//evil/x"), None);
        assert_eq!(resolve("https://a.b/", "rel"), None);
        assert_eq!(pct("repository:a/b:pull"), "repository%3Aa%2Fb%3Apull");
        assert_eq!(
            Platform::parse("linux/arm64/v8").unwrap().to_string(),
            "linux/arm64/v8"
        );
        assert!(Platform::parse("linux").is_err());
        assert!(Platform::parse("linux/a b").is_err());
    }
}
