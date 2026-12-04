//! Hugging Face model references in source and config files (Req 11.14):
//! `from_pretrained("org/model")`, `hf_hub_download(repo_id=...)`,
//! `hf://org/model` and `https://huggingface.co/org/model` become
//! `pkg:huggingface/org/model@<revision>` packages. A revision counts as a
//! version only when it is a full commit hash.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};

/// Longest argument list read after a call name.
const MAX_ARGS: usize = 600;
/// Calls whose first string argument is the repository id.
const POSITIONAL: [&str; 4] = [
    "from_pretrained(",
    "SentenceTransformer(",
    "hf_hub_download(",
    "snapshot_download(",
];
/// Calls whose repository id is passed by keyword only.
const KEYWORD_ONLY: [&str; 2] = ["pipeline(", "InferenceClient("];
const KEYS: [&str; 5] = [
    "pretrained_model_name_or_path",
    "model",
    "model_id",
    "repo_id",
    "model_name_or_path",
];
const NEEDLES: [&[u8]; 7] = [
    b"from_pretrained(",
    b"SentenceTransformer(",
    b"hf_hub_download(",
    b"snapshot_download(",
    b"pipeline(",
    b"huggingface.co/",
    b"hf://",
];

fn has(hay: &[u8], needle: &[u8]) -> bool {
    hay.windows(needle.len()).any(|w| w == needle)
}

fn seg_ok(s: &str) -> bool {
    !s.is_empty()
        && s.len() <= 96
        && s.starts_with(|c: char| c.is_ascii_alphanumeric())
        && s.bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_'))
}

/// `org/name` and nothing else.
fn repo_id_ok(id: &str) -> bool {
    match id.split_once('/') {
        Some((o, n)) => seg_ok(o) && seg_ok(n),
        None => false,
    }
}

fn is_commit(r: &str) -> bool {
    r.len() == 40 && r.bytes().all(|b| b.is_ascii_hexdigit())
}

/// The string literals of an argument list: (keyword or empty, value, is the
/// first positional argument).
fn string_args(args: &str) -> Vec<(String, String, bool)> {
    let mut out = Vec::new();
    let mut depth = 0i32;
    let mut arg_start = 0;
    let b = args.as_bytes();
    let mut i = 0;
    let mut first = true;
    let flush = |seg: &str, first: &mut bool, out: &mut Vec<(String, String, bool)>| {
        let seg = seg.trim();
        if seg.is_empty() {
            return;
        }
        let (key, val) = match seg.split_once('=') {
            Some((k, v))
                if k.trim()
                    .bytes()
                    .all(|c| c.is_ascii_alphanumeric() || c == b'_') =>
            {
                (k.trim(), v.trim())
            }
            _ => ("", seg),
        };
        let q = val.chars().next().filter(|c| matches!(c, '"' | '\''));
        if let Some(q) = q
            && let Some(inner) = val[1..].split(q).next()
            && val[1..].contains(q)
        {
            out.push((key.to_owned(), inner.to_owned(), *first && key.is_empty()));
        }
        *first = false;
    };
    let mut in_str: Option<u8> = None;
    while i < b.len() {
        let c = b[i];
        if let Some(q) = in_str {
            if c == b'\\' {
                i += 1;
            } else if c == q {
                in_str = None;
            }
        } else {
            match c {
                b'"' | b'\'' => in_str = Some(c),
                b'(' | b'[' | b'{' => depth += 1,
                b')' | b']' | b'}' => {
                    if depth == 0 {
                        break;
                    }
                    depth -= 1;
                }
                b',' if depth == 0 => {
                    flush(&args[arg_start..i], &mut first, &mut out);
                    arg_start = i + 1;
                }
                _ => {}
            }
        }
        i += 1;
    }
    flush(&args[arg_start..i.min(args.len())], &mut first, &mut out);
    out
}

fn local_path(ctx: &ParseCtx<'_>, id: &str) -> bool {
    ctx.root.is_some_and(|r| r.join(id).exists())
}

fn add(b: &mut Builder, ctx: &ParseCtx<'_>, id: &str, rev: Option<&str>) {
    if !repo_id_ok(id) || local_path(ctx, id) {
        return;
    }
    let (v, unpinned) = match rev.filter(|r| is_commit(r)) {
        Some(r) => (r.to_ascii_lowercase(), false),
        None => (String::new(), true),
    };
    b.add(
        RawPkg::new("huggingface", id, &v, Relationship::Direct)
            .unpinned(unpinned)
            .tag("ml-model"),
    );
}

pub fn parse_refs(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    if !NEEDLES.iter().any(|n| has(content, n)) {
        return b;
    }
    let text = String::from_utf8_lossy(content);
    for call in POSITIONAL.iter().chain(KEYWORD_ONLY.iter()) {
        let positional = POSITIONAL.contains(call);
        for (at, _) in text.match_indices(call) {
            // A method or function name, not the tail of a longer word.
            let start = at + call.len();
            let end = text.len().min(start + MAX_ARGS);
            let end = (start..=end)
                .rev()
                .find(|e| text.is_char_boundary(*e))
                .unwrap_or(start);
            let args = string_args(&text[start..end]);
            let kw = |k: &str| args.iter().find(|a| a.0 == k).map(|a| a.1.as_str());
            if matches!(kw("repo_type"), Some("dataset" | "space")) {
                continue;
            }
            let rev = kw("revision");
            let id = args
                .iter()
                .find(|a| (positional && a.2) || KEYS.contains(&a.0.as_str()))
                .map(|a| a.1.as_str());
            if let Some(id) = id {
                add(&mut b, ctx, id, rev);
            }
        }
    }
    for (prefix, hub) in [("hf://", true), ("huggingface.co/", false)] {
        for (at, _) in text.match_indices(prefix) {
            let rest = &text[at + prefix.len()..];
            let rest = rest
                .split(['"', '\'', ' ', ')', '>', '\n', '\r', '#', '?', ','])
                .next()
                .unwrap_or("");
            let mut segs = rest.split('/');
            let (Some(o), Some(n)) = (segs.next(), segs.next()) else {
                continue;
            };
            // `datasets/`, `spaces/` and site pages are not models.
            if hub && matches!(o, "datasets" | "spaces" | "buckets")
                || !hub
                    && matches!(
                        o,
                        "datasets"
                            | "spaces"
                            | "docs"
                            | "blog"
                            | "api"
                            | "papers"
                            | "models"
                            | "collections"
                    )
            {
                continue;
            }
            let rev = match (segs.next(), segs.next()) {
                (Some("resolve" | "tree" | "blob"), Some(r)) => Some(r),
                _ => None,
            };
            add(&mut b, ctx, &format!("{o}/{n}"), rev);
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn calls_and_urls() {
        let t = "m = AutoModel.from_pretrained(\"bert-base/uncased\", revision=\"0123456789012345678901234567890123456789\")\np = pipeline(\"text-generation\", model='meta-llama/Llama-2-7b')\nx = from_pretrained(\"./local/dir\")\n# https://huggingface.co/org/model/resolve/main/f.bin\nhf_hub_download(\"o/ds\", \"f\", repo_type=\"dataset\")\nfrom_pretrained(\"gpt2\")\n";
        let ctx = ParseCtx {
            path: "a.py",
            root: None,
            max_file_size: 1 << 20,
        };
        let p = parse_refs(t.as_bytes(), &ctx).finish("a.py");
        let purls: Vec<_> = p.packages.iter().map(|p| p.purl.as_str()).collect();
        assert_eq!(
            purls,
            [
                "pkg:huggingface/bert-base/uncased@0123456789012345678901234567890123456789",
                "pkg:huggingface/meta-llama/Llama-2-7b",
                "pkg:huggingface/org/model"
            ]
        );
    }
}
