//! Hugging Face references (Req 30.6): reads the text of a matched call and
//! decides whether it names a Hub repository without a pinned revision.
//!
//! Pinned means `revision` is a literal 40-hex commit. A branch or tag name
//! is unpinned. A revision or id that is not a literal is not judged, and an
//! id that is not Hub-shaped, names a path inside the Target, or is a dataset
//! builder name (`csv`, `json`, ...) is not a Hub reference.
use std::path::Path;
use std::sync::OnceLock;

use regex::Regex;

/// Dataset loaders that read local files; the argument is not a Hub id.
const DATASET_BUILDERS: [&str; 12] = [
    "csv",
    "json",
    "jsonl",
    "parquet",
    "text",
    "arrow",
    "pandas",
    "imagefolder",
    "audiofolder",
    "webdataset",
    "sql",
    "xml",
];

fn hub_id_shape() -> &'static Regex {
    static RE: OnceLock<Regex> = OnceLock::new();
    RE.get_or_init(|| Regex::new(r"^[A-Za-z0-9][\w.\-]*(?:/[\w.\-]+)?$").expect("static regex"))
}

/// Splits call arguments at top-level commas, keeping quotes and brackets
/// together.
pub(crate) fn split_args(s: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut cur = String::new();
    let mut depth = 0i32;
    let mut quote: Option<char> = None;
    let mut esc = false;
    for c in s.chars() {
        if let Some(q) = quote {
            cur.push(c);
            if esc {
                esc = false;
            } else if c == '\\' {
                esc = true;
            } else if c == q {
                quote = None;
            }
            continue;
        }
        match c {
            '"' | '\'' => {
                quote = Some(c);
                cur.push(c);
            }
            '(' | '[' | '{' => {
                depth += 1;
                cur.push(c);
            }
            ')' | ']' | '}' => {
                depth -= 1;
                cur.push(c);
            }
            ',' if depth == 0 => out.push(std::mem::take(&mut cur)),
            _ => cur.push(c),
        }
    }
    if !cur.trim().is_empty() {
        out.push(cur);
    }
    out.into_iter().map(|a| a.trim().to_owned()).collect()
}

/// `name=value` arguments: the name and the value text.
fn keyword(arg: &str) -> Option<(&str, &str)> {
    let (k, v) = arg.split_once('=')?;
    let k = k.trim();
    if v.starts_with('=') || k.is_empty() || !k.chars().all(|c| c.is_alphanumeric() || c == '_') {
        return None;
    }
    Some((k, v.trim()))
}

/// The content of a plain string literal (no `f` prefix).
fn literal(arg: &str) -> Option<&str> {
    let a = arg.trim();
    let q = a.chars().next()?;
    if !matches!(q, '"' | '\'') || a.len() < 2 || !a.ends_with(q) {
        return None;
    }
    let inner = &a[1..a.len() - 1];
    (!inner.contains(q) && !inner.contains('\\')).then_some(inner)
}

/// A pinned-revision problem found in one call.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Unpinned {
    pub repo: String,
    /// The revision as written, or `None` when the call gives none.
    pub revision: Option<String>,
}

/// Reads the call text `callee(args...)`. `None` means nothing to report.
pub(crate) fn check_call(text: &str, target_root: &Path) -> Option<Unpinned> {
    let open = text.find('(')?;
    let callee = text[..open].trim();
    let name = callee.rsplit('.').next().unwrap_or(callee);
    let inner = text[open + 1..].trim_end();
    let inner = inner.strip_suffix(')').unwrap_or(inner);
    let args = split_args(inner);
    let kw = |key: &str| {
        args.iter()
            .filter_map(|a| keyword(a))
            .find(|(k, _)| *k == key)
            .map(|(_, v)| v)
    };
    let positional: Vec<&String> = args.iter().filter(|a| keyword(a).is_none()).collect();
    let id_arg: Option<&str> = match name {
        "pipeline" => kw("model").or(positional.get(1).map(|s| s.as_str())),
        "hf_hub_download" | "snapshot_download" => {
            kw("repo_id").or(positional.first().map(|s| s.as_str()))
        }
        "load_dataset" => kw("path").or(positional.first().map(|s| s.as_str())),
        _ => kw("pretrained_model_name_or_path")
            .or_else(|| kw("model_name_or_path"))
            .or(positional.first().map(|s| s.as_str())),
    };
    let id = literal(id_arg?)?;
    if !hub_id_shape().is_match(id) || id.starts_with('.') {
        return None;
    }
    if name == "load_dataset" && DATASET_BUILDERS.contains(&id) {
        return None;
    }
    if target_root.join(id).exists() {
        return None;
    }
    let revision = match kw("revision") {
        None => None,
        Some(v) => Some(literal(v)?.to_owned()),
    };
    let pinned = revision
        .as_deref()
        .is_some_and(|r| r.len() == 40 && r.bytes().all(|b| b.is_ascii_hexdigit()));
    (!pinned).then(|| Unpinned {
        repo: id.to_owned(),
        revision,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn check(text: &str) -> Option<Unpinned> {
        check_call(text, Path::new("/nonexistent-target-root"))
    }

    const SHA: &str = "0123456789abcdef0123456789abcdef01234567";

    #[test]
    fn missing_branch_and_tag_revisions_are_unpinned() {
        let u = check("AutoModel.from_pretrained(\"bert-base-uncased\")").unwrap();
        assert_eq!((u.repo.as_str(), u.revision), ("bert-base-uncased", None));
        let u = check("AutoModel.from_pretrained('org/model', revision='main')").unwrap();
        assert_eq!(u.revision.as_deref(), Some("main"));
        assert!(check("snapshot_download(repo_id=\"org/m\", revision=\"v1.0\")").is_some());
    }

    #[test]
    fn a_commit_hash_is_pinned() {
        assert!(
            check(&format!(
                "AutoModel.from_pretrained(\"org/m\", revision=\"{SHA}\")"
            ))
            .is_none()
        );
        assert!(check("AutoModel.from_pretrained(\"org/m\", revision=\"0123\")").is_some());
    }

    #[test]
    fn not_judged_cases() {
        assert!(check("AutoModel.from_pretrained(name)").is_none());
        assert!(check("AutoModel.from_pretrained(\"org/m\", revision=rev)").is_none());
        assert!(check("AutoModel.from_pretrained(\"./local/dir\")").is_none());
        assert!(check("AutoModel.from_pretrained(\"/abs/path\")").is_none());
        assert!(check("AutoModel.from_pretrained(\"a/b/c\")").is_none());
        assert!(check("load_dataset(\"csv\", data_files=\"x.csv\")").is_none());
        assert!(check("load_dataset(\"org/ds\")").is_some());
    }

    #[test]
    fn pipeline_reads_the_model_argument() {
        assert_eq!(
            check("pipeline(\"text-generation\", model=\"org/m\")")
                .unwrap()
                .repo,
            "org/m"
        );
        assert_eq!(check("pipeline(\"ner\", \"org/m\")").unwrap().repo, "org/m");
        assert!(check("pipeline(\"sentiment-analysis\")").is_none());
    }

    #[test]
    fn an_id_naming_a_path_in_the_target_is_local() {
        let dir = std::env::temp_dir().join(format!("bellu-ai-hub-{}", std::process::id()));
        std::fs::create_dir_all(dir.join("mymodel")).unwrap();
        assert!(check_call("AutoModel.from_pretrained(\"mymodel\")", &dir).is_none());
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn split_args_keeps_nested_commas() {
        assert_eq!(split_args("a, f(b, c), \"x,y\", [1, 2]").len(), 4);
    }
}
