//! The outer archive of an image and its manifest: Docker `docker save`
//! (`manifest.json`) and OCI image layout (`oci-layout`, `index.json`,
//! `blobs/<alg>/<hex>`).
//!
//! The archive is indexed first (entry name, data offset, size), because
//! `docker save` writes `manifest.json` last. Names are only ever used as
//! lookup keys here; they are never joined to a path on disk.

use std::collections::HashMap;
use std::fs::File;
use std::io::{self, BufReader, Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};

use serde_json::Value;
use sha2::{Digest as _, Sha256};

use super::gzip::GzipReader;
use super::tar::{Kind, NotTar, TarReader, looks_like_tar};
use super::{ImageError, ImageLimits, Limited, hex, read_err_outer};
use bellu_scan_finding::Warning;

/// Largest JSON document (manifest, index, config) that is read.
const MAX_JSON: u64 = 8 * 1024 * 1024;
/// Entries of the outer archive that are indexed.
const MAX_OUTER_ENTRIES: usize = 200_000;
/// Hops through symbolic links of the outer archive (old `docker save`).
const MAX_ALIAS_HOPS: usize = 4;

pub const WARN_IMAGE_MANIFEST: &str = "image_manifest";

#[derive(Debug, Clone)]
enum Slot {
    File { offset: u64, size: u64 },
    Alias(String),
}

/// The indexed outer archive.
pub(crate) struct Outer {
    /// The plain (not gzip) tar file that holds the data.
    data: PathBuf,
    entries: HashMap<String, Slot>,
}

fn norm(name: &[u8]) -> Option<String> {
    let s = std::str::from_utf8(name).ok()?;
    let mut parts: Vec<&str> = Vec::new();
    for c in s.split('/') {
        match c {
            "" | "." => {}
            ".." => {
                parts.pop()?;
            }
            c => parts.push(c),
        }
    }
    Some(parts.join("/"))
}

impl Outer {
    /// Opens `src`, which may be gzip-compressed (then it is expanded to
    /// `scratch/outer.tar`), and indexes it. [`ImageError::NotAnImage`] when
    /// it is no tar archive or holds no image manifest.
    pub(crate) fn open(
        src: &Path,
        scratch: &Path,
        limits: &ImageLimits,
    ) -> Result<Outer, ImageError> {
        let mut f =
            File::open(src).map_err(|e| ImageError::Io(format!("{}: {e}", src.display())))?;
        let mut head = [0u8; 512];
        let n = read_up_to(&mut f, &mut head)
            .map_err(|e| ImageError::Io(format!("{}: {e}", src.display())))?;
        f.seek(SeekFrom::Start(0))
            .map_err(|e| ImageError::Io(e.to_string()))?;
        let data = if n >= 2 && head[0] == 0x1f && head[1] == 0x8b {
            let mut gz = GzipReader::new(BufReader::new(f));
            let mut first = [0u8; 512];
            match read_up_to(&mut gz, &mut first) {
                Ok(512) if looks_like_tar(&first) => {}
                _ => return Err(ImageError::NotAnImage),
            }
            let out = scratch.join("outer.tar");
            let mut o = File::create(&out)
                .map_err(|e| ImageError::Io(format!("{}: {e}", out.display())))?;
            io::Write::write_all(&mut o, &first).map_err(|e| ImageError::Io(e.to_string()))?;
            let budget = std::rc::Rc::new(std::cell::Cell::new(limits.max_total_bytes));
            let mut limited = Limited::new(gz, budget);
            io::copy(&mut limited, &mut o).map_err(|e| read_err_outer(&e, limits))?;
            out
        } else if n == 512 && looks_like_tar(&head) {
            src.to_path_buf()
        } else {
            return Err(ImageError::NotAnImage);
        };
        let entries = index(&data)?;
        let has = |n: &str| entries.contains_key(n);
        if !has("manifest.json") && !has("oci-layout") && !has("index.json") {
            return Err(ImageError::NotAnImage);
        }
        Ok(Outer { data, entries })
    }

    fn lookup(&self, name: &str) -> Option<(u64, u64)> {
        let mut key = norm(name.as_bytes())?;
        for _ in 0..=MAX_ALIAS_HOPS {
            match self.entries.get(&key)? {
                Slot::File { offset, size } => return Some((*offset, *size)),
                Slot::Alias(target) => {
                    // A link target is relative to the directory of the link.
                    let dir = key.rsplit_once('/').map_or("", |(d, _)| d);
                    key = norm(format!("{dir}/{target}").as_bytes())?;
                }
            }
        }
        None
    }

    pub(crate) fn contains(&self, name: &str) -> bool {
        self.lookup(name).is_some()
    }

    /// The size of the blob, if the archive has it.
    pub(crate) fn size_of(&self, name: &str) -> Option<u64> {
        self.lookup(name).map(|(_, s)| s)
    }

    /// A reader over the blob's bytes.
    pub(crate) fn open_blob(&self, name: &str) -> io::Result<io::Take<File>> {
        let (offset, size) = self
            .lookup(name)
            .ok_or_else(|| io::Error::new(io::ErrorKind::NotFound, "blob is not in the archive"))?;
        let mut f = File::open(&self.data)?;
        f.seek(SeekFrom::Start(offset))?;
        Ok(f.take(size))
    }

    /// The bytes of a small blob.
    fn read_small(&self, name: &str) -> Result<Vec<u8>, ImageError> {
        let size = self
            .size_of(name)
            .ok_or_else(|| ImageError::Invalid(format!("`{name}` is not in the archive")))?;
        if size > MAX_JSON {
            return Err(ImageError::Invalid(format!(
                "`{name}` is larger than {MAX_JSON} bytes"
            )));
        }
        let mut v = Vec::new();
        self.open_blob(name)
            .and_then(|mut r| r.read_to_end(&mut v))
            .map_err(|e| ImageError::Corrupt {
                layer: None,
                reason: format!("cannot read `{name}`: {e}"),
            })?;
        if (v.len() as u64) < size {
            return Err(ImageError::Corrupt {
                layer: None,
                reason: format!("`{name}` is cut off"),
            });
        }
        Ok(v)
    }

    fn read_json(&self, name: &str) -> Result<Value, ImageError> {
        let bytes = self.read_small(name)?;
        serde_json::from_slice(&bytes)
            .map_err(|e| ImageError::Invalid(format!("`{name}` is not valid JSON: {e}")))
    }
}

fn read_up_to(r: &mut impl Read, buf: &mut [u8]) -> io::Result<usize> {
    let mut got = 0;
    while got < buf.len() {
        let n = r.read(&mut buf[got..])?;
        if n == 0 {
            break;
        }
        got += n;
    }
    Ok(got)
}

fn index(path: &Path) -> Result<HashMap<String, Slot>, ImageError> {
    let f = File::open(path).map_err(|e| ImageError::Io(format!("{}: {e}", path.display())))?;
    let mut tar = TarReader::new(BufReader::new(f));
    let mut out = HashMap::new();
    let mut count = 0usize;
    loop {
        let h = match tar.next() {
            Ok(Some(h)) => h,
            Ok(None) => break,
            Err(e) if e.get_ref().is_some_and(|i| i.is::<NotTar>()) => {
                return Err(ImageError::NotAnImage);
            }
            Err(e) => {
                return Err(ImageError::Corrupt {
                    layer: None,
                    reason: e.to_string(),
                });
            }
        };
        count += 1;
        if count > MAX_OUTER_ENTRIES {
            return Err(ImageError::Limit(format!(
                "the image archive has more than {MAX_OUTER_ENTRIES} entries"
            )));
        }
        let Some(name) = norm(&h.name) else { continue };
        match h.kind {
            Kind::File => {
                out.insert(
                    name,
                    Slot::File {
                        offset: tar.position(),
                        size: h.size,
                    },
                );
            }
            Kind::Symlink => {
                if let Ok(t) = String::from_utf8(h.link.clone()) {
                    out.insert(name, Slot::Alias(t));
                }
            }
            _ => {}
        }
    }
    Ok(out)
}

/// One layer to apply.
#[derive(Debug, Clone)]
pub(crate) struct LayerRef {
    /// Name of the blob in the outer archive.
    pub blob: String,
    /// Digest of the uncompressed tar from the image config, if known.
    pub diff_id: Option<String>,
    /// Digest of the blob as stored, when the manifest gives one.
    pub blob_digest: Option<String>,
    /// Size of the blob the manifest gives, if any.
    pub blob_size: Option<u64>,
    pub created_by: Option<String>,
}

impl LayerRef {
    /// The text that names the layer in messages and tags: the diff ID, or
    /// the blob digest, or the blob name.
    pub(crate) fn label(&self) -> String {
        self.diff_id
            .clone()
            .or_else(|| self.blob_digest.clone())
            .unwrap_or_else(|| self.blob.clone())
    }
}

pub(crate) struct Plan {
    pub base: Option<super::base::BaseImage>,
    pub name: String,
    pub layers: Vec<LayerRef>,
    pub warnings: Vec<Warning>,
}

fn strings(v: &Value) -> Vec<String> {
    v.as_array()
        .map(|a| {
            a.iter()
                .filter_map(|x| x.as_str().map(str::to_owned))
                .collect()
        })
        .unwrap_or_default()
}

/// `diff_ids` and the `created_by` of every non-empty history entry.
fn config_info(cfg: &Value) -> (Vec<String>, Vec<Option<String>>) {
    let diff = strings(&cfg["rootfs"]["diff_ids"]);
    let created = cfg["history"]
        .as_array()
        .map(|h| {
            h.iter()
                .filter(|e| !e["empty_layer"].as_bool().unwrap_or(false))
                .map(|e| {
                    e["created_by"]
                        .as_str()
                        .map(|s| s.chars().take(200).collect())
                })
                .collect()
        })
        .unwrap_or_default();
    (diff, created)
}

fn sha256_hex(digest: &str) -> Option<&str> {
    let h = digest.strip_prefix("sha256:")?;
    (h.len() == 64 && h.bytes().all(|b| b.is_ascii_hexdigit())).then_some(h)
}

fn host_arch() -> &'static str {
    match std::env::consts::ARCH {
        "x86_64" => "amd64",
        "aarch64" => "arm64",
        "x86" => "386",
        other => other,
    }
}

pub(crate) fn plan(outer: &Outer, src: &Path, limits: &ImageLimits) -> Result<Plan, ImageError> {
    let mut warnings = Vec::new();
    let fallback = src
        .file_name()
        .map_or_else(|| "image".to_owned(), |n| n.to_string_lossy().into_owned());
    let (name, layer_names, config, oci_digests) = if outer.contains("manifest.json") {
        docker_manifest(outer, &mut warnings, &fallback)?
    } else {
        oci_manifest(outer, &mut warnings, &fallback)?
    };
    if layer_names.len() > limits.max_layers {
        return Err(ImageError::Limit(format!(
            "the image has {} layers; the limit is {}",
            layer_names.len(),
            limits.max_layers
        )));
    }
    let base = config.as_ref().and_then(super::base::base_from_config);
    let (mut diff, created) = match &config {
        Some(c) => config_info(c),
        None => (Vec::new(), Vec::new()),
    };
    if !diff.is_empty() && diff.len() != layer_names.len() {
        warnings.push(Warning::new(
            WARN_IMAGE_MANIFEST,
            format!(
                "the image config lists {} layer digests for {} layers; layers are named by their blob and the digests are not checked",
                diff.len(),
                layer_names.len()
            ),
        ));
        diff.clear();
    }
    let use_created = created.len() == layer_names.len();
    let layers = layer_names
        .into_iter()
        .enumerate()
        .map(|(i, blob)| {
            let (blob_digest, blob_size) = oci_digests.get(i).cloned().unwrap_or((None, None));
            LayerRef {
                blob,
                diff_id: diff.get(i).cloned(),
                blob_digest,
                blob_size,
                created_by: use_created.then(|| created[i].clone()).flatten(),
            }
        })
        .collect();
    Ok(Plan {
        base,
        name,
        layers,
        warnings,
    })
}

type Parsed = (
    String,
    Vec<String>,
    Option<Value>,
    Vec<(Option<String>, Option<u64>)>,
);

fn docker_manifest(
    outer: &Outer,
    warnings: &mut Vec<Warning>,
    fallback: &str,
) -> Result<Parsed, ImageError> {
    let m = outer.read_json("manifest.json")?;
    let arr = m
        .as_array()
        .filter(|a| !a.is_empty())
        .ok_or_else(|| ImageError::Invalid("`manifest.json` lists no image".to_owned()))?;
    if arr.len() > 1 {
        warnings.push(Warning::new(
            WARN_IMAGE_MANIFEST,
            format!(
                "the archive holds {} images; only the first one is scanned",
                arr.len()
            ),
        ));
    }
    let e = &arr[0];
    let layers = strings(&e["Layers"]);
    if layers.is_empty() {
        return Err(ImageError::Invalid(
            "`manifest.json` lists no layers".to_owned(),
        ));
    }
    let name = strings(&e["RepoTags"])
        .into_iter()
        .next()
        .unwrap_or_else(|| fallback.to_owned());
    let config = e["Config"]
        .as_str()
        .filter(|c| outer.contains(c))
        .map(|c| outer.read_json(c))
        .transpose()?;
    let n = layers.len();
    Ok((name, layers, config, vec![(None, None); n]))
}

fn oci_manifest(
    outer: &Outer,
    warnings: &mut Vec<Warning>,
    fallback: &str,
) -> Result<Parsed, ImageError> {
    if !outer.contains("index.json") {
        return Err(ImageError::Invalid(
            "the OCI layout has no `index.json`".to_owned(),
        ));
    }
    let mut node = outer.read_json("index.json")?;
    let mut name: Option<String> = None;
    for _ in 0..4 {
        if node["manifests"].is_array() {
            let list = node["manifests"].as_array().cloned().unwrap_or_default();
            let usable: Vec<&Value> = list
                .iter()
                .filter(|d| {
                    d["annotations"]["vnd.docker.reference.type"].as_str()
                        != Some("attestation-manifest")
                })
                .collect();
            let want = usable
                .iter()
                .find(|d| {
                    d["platform"]["os"].as_str() == Some("linux")
                        && d["platform"]["architecture"].as_str() == Some(host_arch())
                })
                .or_else(|| usable.first())
                .ok_or_else(|| {
                    ImageError::Invalid("the OCI index lists no image manifest".to_owned())
                })?;
            if usable.len() > 1 && name.is_none() {
                warnings.push(Warning::new(
                    WARN_IMAGE_MANIFEST,
                    format!(
                        "the OCI index lists {} manifests; the one for linux/{} (or else the first) is scanned",
                        usable.len(),
                        host_arch()
                    ),
                ));
            }
            if name.is_none() {
                name = want["annotations"]["org.opencontainers.image.ref.name"]
                    .as_str()
                    .or_else(|| want["annotations"]["io.containerd.image.name"].as_str())
                    .map(str::to_owned);
            }
            let digest = want["digest"]
                .as_str()
                .ok_or_else(|| ImageError::Invalid("an OCI descriptor has no digest".to_owned()))?;
            node = read_by_digest(outer, digest, warnings)?;
        } else {
            break;
        }
    }
    let config_desc = &node["config"];
    let layers = node["layers"]
        .as_array()
        .filter(|l| !l.is_empty())
        .ok_or_else(|| ImageError::Invalid("the OCI manifest lists no layers".to_owned()))?;
    let config = match config_desc["digest"].as_str() {
        Some(d) => Some(read_by_digest(outer, d, warnings)?),
        None => None,
    };
    let mut names = Vec::new();
    let mut digests = Vec::new();
    for l in layers {
        let d = l["digest"]
            .as_str()
            .ok_or_else(|| ImageError::Invalid("an OCI layer has no digest".to_owned()))?;
        names.push(blob_name(d)?);
        digests.push((Some(d.to_owned()), l["size"].as_u64()));
    }
    Ok((
        name.unwrap_or_else(|| fallback.to_owned()),
        names,
        config,
        digests,
    ))
}

fn blob_name(digest: &str) -> Result<String, ImageError> {
    let (alg, hex) = digest
        .split_once(':')
        .filter(|(a, h)| {
            !a.is_empty()
                && !h.is_empty()
                && a.bytes().all(|b| b.is_ascii_alphanumeric())
                && h.bytes().all(|b| b.is_ascii_alphanumeric())
        })
        .ok_or_else(|| ImageError::Invalid(format!("`{digest}` is not a valid digest")))?;
    Ok(format!("blobs/{alg}/{hex}"))
}

/// A JSON blob named by digest; its content is checked against the digest.
fn read_by_digest(
    outer: &Outer,
    digest: &str,
    warnings: &mut Vec<Warning>,
) -> Result<Value, ImageError> {
    let name = blob_name(digest)?;
    let bytes = outer.read_small(&name)?;
    match sha256_hex(digest) {
        Some(want) => {
            let got = hex(&Sha256::digest(&bytes));
            if got != want {
                return Err(ImageError::Corrupt {
                    layer: None,
                    reason: format!("`{name}` has digest sha256:{got}, not {digest}"),
                });
            }
        }
        None => warnings.push(Warning::new(
            WARN_IMAGE_MANIFEST,
            format!("digest `{digest}` uses an algorithm other than sha256 and is not checked"),
        )),
    }
    serde_json::from_slice(&bytes)
        .map_err(|e| ImageError::Invalid(format!("`{name}` is not valid JSON: {e}")))
}
