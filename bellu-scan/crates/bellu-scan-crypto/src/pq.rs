//! Post-quantum algorithms named in source code (Requirement 29.6, design:
//! Crypto_Engine, "PQ-ready inventory"). Study_Note `crypto.md`: the idea of a
//! name table matched with identifier boundaries, longest spelling first, one
//! match per line and algorithm, comments skipped, is taken from the Study_Note;
//! the table, the matcher and the wording are this crate's own.
//!
//! The result is an info Finding with the tags `pqc-inventory` and `pq-ready`.
//! It is inventory, not a vulnerability. The CBOM writer reads the
//! `algorithm:` and `parameter-set:` tags.
use bellu_scan_core::Sink;
use bellu_scan_finding::{
    ALGORITHM_TAG_PREFIX, CodeDetails, Details, Engine as EngineName, Finding, FingerprintSource,
    LineRange, NewFinding, PARAMETER_SET_TAG_PREFIX, Severity, cnsa2_status,
};
use bellu_scan_walker::FileInput;
use regex::Regex;
use std::collections::BTreeSet;
use std::sync::OnceLock;

use crate::checks::RULE_SOURCE_PQ_INVENTORY;

/// Hybrid key exchange prefix: a classical group joined to ML-KEM or Kyber.
const HYBRID: &str = r"(?:(?P<h>x25519|x448|secp256r1|secp384r1|p-?256|p-?384)[-_ ]?)?";

struct Patterns {
    kem: Regex,
    dsa: Regex,
    slh: Regex,
    stateful: Regex,
}

fn patterns() -> Option<&'static Patterns> {
    static P: OnceLock<Option<Patterns>> = OnceLock::new();
    P.get_or_init(|| {
        Some(Patterns {
            // `Kyber` needs a size: a bare word is too common.
            kem: Regex::new(&format!(
                r"(?i){HYBRID}(?:(?P<n>ml[-_ ]?kem)(?:[-_ ]?(?P<p>512|768|1024))?|(?P<k>kyber)[-_ ]?(?P<kp>512|768|1024))"
            ))
            .ok()?,
            dsa: Regex::new(r"(?i)(?:(?P<n>ml[-_ ]?dsa)(?:[-_ ]?(?P<p>44|65|87))?|(?P<d>dilithium[2358]?))")
                .ok()?,
            slh: Regex::new(
                r"(?i)(?:slh[-_ ]?dsa|sphincs\+?)(?:[-_ ]?(?P<p>(?:sha2|shake)[-_ ]?(?:128|192|256)[sf]))?",
            )
            .ok()?,
            // `LMS` alone is a common abbreviation, so only the spellings of
            // RFC 8554 and RFC 8391 count.
            stateful: Regex::new(r"(?i)(?P<x>xmss(?:[-_ ]?mt)?)|(?P<l>lms[-_]sha256|hss[-_]lms|lmots)")
                .ok()?,
        })
    })
    .as_ref()
}

/// One post-quantum name found on a line.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct PqUse {
    pub algorithm: &'static str,
    pub parameter_set: Option<String>,
    pub hybrid: bool,
    /// Pre-standard spelling (`Kyber`, `Dilithium`, `SPHINCS+`).
    pub pre_standard: bool,
}

fn alnum(c: Option<char>) -> bool {
    c.is_some_and(|c| c.is_ascii_alphanumeric())
}

/// A match whose neighbours are not letters or digits.
fn bounded(line: &str, start: usize, end: usize) -> bool {
    !alnum(line[..start].chars().next_back()) && !alnum(line[end..].chars().next())
}

fn norm_slh(p: &str) -> String {
    let p = p.replace(['_', ' '], "-");
    let (hash, rest) = p.split_once('-').unwrap_or((&p, ""));
    let mut rest = rest.trim_start_matches('-').to_owned();
    if let Some(last) = rest.pop() {
        rest.push(last.to_ascii_lowercase());
    }
    format!("{}-{rest}", hash.to_ascii_uppercase())
}

/// Post-quantum names on one line, one entry per distinct use.
pub fn uses_in_line(line: &str) -> Vec<PqUse> {
    let Some(p) = patterns() else {
        return Vec::new();
    };
    let mut out = BTreeSet::new();
    for c in p.kem.captures_iter(line) {
        let Some(m) = c.get(0) else { continue };
        if !bounded(line, m.start(), m.end()) {
            continue;
        }
        let pre = c.name("k").is_some();
        let param = c
            .name("p")
            .or_else(|| c.name("kp"))
            .map(|x| x.as_str().to_owned());
        out.insert(PqUse {
            algorithm: "ML-KEM",
            parameter_set: if pre { None } else { param },
            hybrid: c.name("h").is_some(),
            pre_standard: pre,
        });
    }
    for c in p.dsa.captures_iter(line) {
        let Some(m) = c.get(0) else { continue };
        if !bounded(line, m.start(), m.end()) {
            continue;
        }
        let pre = c.name("d").is_some();
        out.insert(PqUse {
            algorithm: "ML-DSA",
            parameter_set: c.name("p").map(|x| x.as_str().to_owned()),
            hybrid: false,
            pre_standard: pre,
        });
    }
    for c in p.slh.captures_iter(line) {
        let Some(m) = c.get(0) else { continue };
        if !bounded(line, m.start(), m.end()) {
            continue;
        }
        out.insert(PqUse {
            algorithm: "SLH-DSA",
            parameter_set: c.name("p").map(|x| norm_slh(x.as_str())),
            hybrid: false,
            pre_standard: m.as_str().to_ascii_lowercase().starts_with("sphincs"),
        });
    }
    for c in p.stateful.captures_iter(line) {
        let Some(m) = c.get(0) else { continue };
        if !bounded(line, m.start(), m.end()) {
            continue;
        }
        out.insert(PqUse {
            algorithm: if c.name("x").is_some() { "XMSS" } else { "LMS" },
            parameter_set: None,
            hybrid: false,
            pre_standard: false,
        });
    }
    out.into_iter().collect()
}

/// A line that holds only a comment.
fn is_comment(line: &str) -> bool {
    let t = line.trim_start();
    // `#include <oqs/ml_kem.h>` is code, not a comment.
    if ["#include", "#import", "#define", "#use"]
        .iter()
        .any(|d| t.starts_with(d))
    {
        return false;
    }
    t.starts_with("//") || t.starts_with('#') || t.starts_with("/*") || t.starts_with('*')
}

fn name_of(u: &PqUse) -> String {
    match &u.parameter_set {
        Some(p) => format!("{}-{p}", u.algorithm),
        None => u.algorithm.to_owned(),
    }
}

/// Emits one info Finding per (line, post-quantum use) of a source file.
pub fn scan(file: &FileInput, language: &str, sink: &mut dyn Sink) {
    let text = String::from_utf8_lossy(&file.content);
    // Cheap exit for the common file: no candidate substring at all.
    let lower = text.to_ascii_lowercase();
    if [
        "kem",
        "kyber",
        "dsa",
        "dilithium",
        "sphincs",
        "xmss",
        "lms",
        "lmots",
    ]
    .iter()
    .all(|k| !lower.contains(k))
    {
        return;
    }
    for (i, line) in text.lines().enumerate() {
        if is_comment(line) {
            continue;
        }
        let Ok(n) = u32::try_from(i + 1) else { break };
        for u in uses_in_line(line) {
            emit(file, language, n, line, &u, sink);
        }
    }
}

fn emit(
    file: &FileInput,
    language: &str,
    line_no: u32,
    line: &str,
    u: &PqUse,
    sink: &mut dyn Sink,
) {
    let Ok(lines) = LineRange::new(line_no, line_no) else {
        return;
    };
    let name = name_of(u);
    let evidence = format!("{name}: {}", line.trim());
    let status = cnsa2_status(u.algorithm, u.parameter_set.as_deref());
    let cnsa = match status {
        Some(bellu_scan_finding::Cnsa2Status::Approved) => " CNSA 2.0 names it.",
        Some(_) => " CNSA 2.0 names ML-KEM-1024, ML-DSA-87, LMS and XMSS only.",
        None => "",
    };
    let mut extra = String::new();
    if u.hybrid {
        extra.push_str(
            " It is a hybrid with a classical group, which stays quantum-vulnerable on its own.",
        );
    }
    if u.pre_standard {
        extra
            .push_str(" The spelling is a pre-standard name and may not match the final standard.");
    }
    let mut tags: BTreeSet<String> = BTreeSet::new();
    tags.insert("crypto".into());
    tags.insert("pqc-inventory".into());
    tags.insert("pq-ready".into());
    tags.insert(format!("{ALGORITHM_TAG_PREFIX}{}", u.algorithm));
    if let Some(p) = &u.parameter_set {
        tags.insert(format!("{PARAMETER_SET_TAG_PREFIX}{p}"));
    }
    if u.hybrid {
        tags.insert("hybrid".into());
    }
    let fp = format!("{RULE_SOURCE_PQ_INVENTORY}:{name}:{}", line.trim());
    let nf = NewFinding {
        rule_id: RULE_SOURCE_PQ_INVENTORY.to_owned(),
        title: "Post-quantum algorithm in source".to_owned(),
        description: format!(
            "{name} is a NIST post-quantum algorithm. Listed for cryptographic inventory.{cnsa}{extra}"
        ),
        severity: Severity::Info,
        file: file.meta.path.clone(),
        lines,
        evidence,
        fingerprint: FingerprintSource::Snippet(&fp),
        tags: tags.into_iter().collect(),
        engines: vec![EngineName::Crypto],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: language.to_owned(),
            cwe: String::new(),
            trace: Vec::new(),
            context: None,
            fix: None,
        }),
    };
    if let Ok(f) = Finding::new(nf) {
        sink.finding(f.into());
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn names(line: &str) -> Vec<String> {
        uses_in_line(line).iter().map(name_of).collect()
    }

    #[test]
    fn standard_names_and_sizes() {
        assert_eq!(names("kem = ML-KEM-1024"), ["ML-KEM-1024"]);
        assert_eq!(names("use ml_dsa_65;"), ["ML-DSA-65"]);
        assert_eq!(names("SLH-DSA-SHA2-128s"), ["SLH-DSA-SHA2-128s"]);
        assert_eq!(names("xmss"), ["XMSS"]);
        assert_eq!(names("ML-KEM"), ["ML-KEM"]);
    }

    #[test]
    fn hybrid_is_one_kem_use() {
        let u = uses_in_line("curves = X25519MLKEM768");
        assert_eq!(u.len(), 1);
        assert!(u[0].hybrid);
        assert_eq!(name_of(&u[0]), "ML-KEM-768");
    }

    #[test]
    fn pre_standard_names() {
        let u = uses_in_line("Kyber768 and Dilithium3");
        assert!(u.iter().all(|x| x.pre_standard));
        assert_eq!(u.len(), 2);
    }

    #[test]
    fn identifier_boundaries_and_ambiguous_words() {
        assert!(names("html_kem = 1").is_empty());
        assert!(names("KyberSwap.swap()").is_empty());
        assert!(names("kyber").is_empty());
        assert!(names("LMS course list").is_empty());
        assert!(names("RSA-2048 and ecdsa").is_empty());
    }

    #[test]
    fn comments_are_skipped_by_scan_helper() {
        assert!(is_comment("  // ML-KEM"));
        assert!(is_comment("# ML-KEM"));
        assert!(!is_comment("let k = ML_KEM;"));
    }
}
