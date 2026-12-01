//! AI model files (Req 11.14): GGUF, safetensors and ONNX. Only the header is
//! read, with explicit bounds, so a hostile file cannot make the reader
//! allocate or loop without limit. A model has no registry identity, so the
//! purl is `pkg:generic/<name>@<version>` and the package carries the
//! `ml-model` tag.
use bellu_scan_finding::Relationship;
use serde_json::Value;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::base_of;

/// A string longer than this in a header is not a name.
const MAX_STR: usize = 1 << 20;
/// Header entries read from a GGUF file.
const MAX_KV: u64 = 4096;
/// Largest safetensors JSON header read.
const MAX_ST_HEADER: u64 = 64 << 20;

struct Info {
    name: Option<String>,
    version: Option<String>,
    license: Option<String>,
    /// Set when the header could not be read to the end.
    problem: Option<String>,
}

/// A little-endian cursor over a byte slice; every read is bounds checked.
struct Cur<'a> {
    d: &'a [u8],
    at: usize,
}

impl<'a> Cur<'a> {
    fn take(&mut self, n: usize) -> Option<&'a [u8]> {
        let end = self.at.checked_add(n)?;
        let s = self.d.get(self.at..end)?;
        self.at = end;
        Some(s)
    }
    fn u32(&mut self) -> Option<u32> {
        Some(u32::from_le_bytes(self.take(4)?.try_into().ok()?))
    }
    fn u64(&mut self) -> Option<u64> {
        Some(u64::from_le_bytes(self.take(8)?.try_into().ok()?))
    }
    fn string(&mut self, wide: bool) -> Option<&'a [u8]> {
        let n = if wide {
            self.u64()?
        } else {
            u64::from(self.u32()?)
        };
        let n = usize::try_from(n).ok().filter(|n| *n <= MAX_STR)?;
        self.take(n)
    }
}

/// Fixed byte size of a GGUF scalar type, `None` for string, array, unknown.
fn gguf_size(ty: u32) -> Option<usize> {
    match ty {
        0 | 1 | 7 => Some(1),
        2 | 3 => Some(2),
        4..=6 => Some(4),
        10..=12 => Some(8),
        _ => None,
    }
}

fn stem(path: &str) -> String {
    let base = base_of(path);
    base.rsplit_once('.').map_or(base, |(s, _)| s).to_owned()
}

fn gguf_info(d: &[u8]) -> Result<Info, String> {
    let mut c = Cur { d, at: 0 };
    if c.take(4) != Some(b"GGUF") {
        return Err("not a GGUF file".to_owned());
    }
    let version = c.u32().ok_or("truncated header")?;
    if !(1..=3).contains(&version) {
        return Err(format!("unsupported GGUF version {version}"));
    }
    let wide = version >= 2;
    let (_tensors, kvs) = if wide {
        (c.u64(), c.u64())
    } else {
        (c.u32().map(u64::from), c.u32().map(u64::from))
    };
    let kvs = kvs.ok_or("truncated header")?.min(MAX_KV);
    let mut info = Info {
        name: None,
        version: None,
        license: None,
        problem: None,
    };
    for _ in 0..kvs {
        let Some(key) = c.string(wide) else {
            info.problem = Some("GGUF key is truncated or too long".to_owned());
            break;
        };
        // The `general.*` keys come first; stop at the first other key.
        if !key.starts_with(b"general.") {
            break;
        }
        let Some(ty) = c.u32() else { break };
        if ty == 8 {
            let Some(v) = c.string(wide) else {
                info.problem = Some("GGUF string is truncated or too long".to_owned());
                break;
            };
            let v = String::from_utf8_lossy(v).trim().to_owned();
            match key {
                b"general.name" => info.name = Some(v),
                b"general.version" => info.version = Some(v),
                b"general.license" => info.license = Some(v),
                _ => {}
            }
        } else if let Some(n) = gguf_size(ty) {
            if c.take(n).is_none() {
                break;
            }
        } else {
            // An array or unknown type among the general keys: stop.
            break;
        }
    }
    Ok(info)
}

fn safetensors_info(d: &[u8]) -> Result<Info, String> {
    let mut c = Cur { d, at: 0 };
    let n = c.u64().ok_or("truncated header")?;
    if n > MAX_ST_HEADER {
        return Err("header length over the limit".to_owned());
    }
    let n = usize::try_from(n).map_err(|e| e.to_string())?;
    let raw = c.take(n).ok_or("header longer than the file")?;
    let v: Value = serde_json::from_slice(raw).map_err(|e| format!("header: {e}"))?;
    let meta = v.get("__metadata__");
    let get = |keys: &[&str]| {
        keys.iter().find_map(|k| {
            meta.and_then(|m| m.get(*k))
                .and_then(Value::as_str)
                .filter(|s| !s.is_empty())
                .map(str::to_owned)
        })
    };
    Ok(Info {
        name: get(&["name", "model_name", "modelId"]),
        version: get(&["version", "model_version"]),
        license: get(&["license"]),
        problem: None,
    })
}

/// A protobuf varint, at most ten bytes.
fn varint(c: &mut Cur<'_>) -> Option<u64> {
    let mut v = 0u64;
    for i in 0..10 {
        let b = *c.take(1)?.first()?;
        v |= u64::from(b & 0x7f) << (7 * i);
        if b & 0x80 == 0 {
            return Some(v);
        }
    }
    None
}

/// The top-level fields of an ONNX `ModelProto` that name the model:
/// `model_version` (5) is read and `ir_version` (1) proves the format; other fields are
/// skipped by their length, so a model with a multi-gigabyte graph is cheap.
fn onnx_info(d: &[u8]) -> Result<Info, String> {
    let mut c = Cur { d, at: 0 };
    let mut info = Info {
        name: None,
        version: None,
        license: None,
        problem: None,
    };
    let mut seen_ir = false;
    for _ in 0..4096 {
        if c.at >= d.len() {
            break;
        }
        let Some(tag) = varint(&mut c) else { break };
        let (field, wire) = (tag >> 3, tag & 7);
        match wire {
            0 => {
                let Some(v) = varint(&mut c) else { break };
                if field == 1 {
                    seen_ir = true;
                } else if field == 5 && v > 0 {
                    info.version = Some(v.to_string());
                }
            }
            1 => {
                if c.take(8).is_none() {
                    break;
                }
            }
            5 => {
                if c.take(4).is_none() {
                    break;
                }
            }
            2 => {
                let Some(n) = varint(&mut c).and_then(|n| usize::try_from(n).ok()) else {
                    break;
                };
                if c.take(n).is_none() {
                    break;
                }
            }
            _ => break,
        }
    }
    if seen_ir {
        Ok(info)
    } else {
        Err("not an ONNX ModelProto".to_owned())
    }
}

#[derive(Clone, Copy)]
pub enum Kind {
    Gguf,
    Safetensors,
    Onnx,
}

pub fn parse_model(kind: Kind, content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let info = match kind {
        Kind::Gguf => gguf_info(content),
        Kind::Safetensors => safetensors_info(content),
        Kind::Onnx => onnx_info(content),
    };
    let file_stem = stem(ctx.path);
    if let Ok(i) = &info
        && let Some(p) = &i.problem
    {
        b.fail(p.clone());
    }
    let info = match info {
        Ok(i) => i,
        Err(e) => {
            // The file is still a model: report it by file name.
            b.fail(e);
            Info {
                name: None,
                version: None,
                license: None,
                problem: None,
            }
        }
    };
    // `general.name` is free text ("Llama 3 8B Instruct"): keep it only when it
    // can stand as a package name, else fall back to the file name.
    let name = info
        .name
        .filter(|n| !n.is_empty() && !n.contains(char::is_whitespace) && n.len() <= 200)
        .unwrap_or(file_stem);
    let version = info.version.unwrap_or_default();
    let mut p = RawPkg::new("generic", &name, &version, Relationship::Direct)
        .unpinned(version.is_empty())
        .tag("ml-model");
    if let Some(l) = info.license.filter(|l| !l.is_empty()) {
        p = p.licenses(vec![l]);
    }
    b.add(p);
    b
}
