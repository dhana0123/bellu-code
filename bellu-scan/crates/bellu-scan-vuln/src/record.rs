//! The advisory record as the client stores and returns it.
//!
//! A [`Record`] is the OSV record that range matching reads ([`Advisory`])
//! plus the fields severity selection needs (`severity[]`, `summary`,
//! `database_specific`) and the BSKG extras. Absent stays absent: a missing
//! `bskg.kev` or `bskg.epss` is `None`, never `false` or `0` (Req 15.8), and
//! the cache round trip keeps it that way.
//!
//! Records come from untrusted responses. [`Record::validate`] rejects a
//! malformed record and [`Record::sanitize`] strips control characters and
//! truncates every string (Req 14.18).
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::osv::Advisory;

const MAX_ID: usize = 256;
const MAX_NAME: usize = 512;
const MAX_TEXT: usize = 4096;
const MAX_LIST: usize = 10_000;

/// One advisory with everything later stages read.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Record {
    #[serde(flatten)]
    pub osv: Advisory,
    pub summary: String,
    pub severity: Vec<SeverityEntry>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub database_specific: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub bskg: Option<BskgData>,
}

/// An OSV `severity[]` entry, for example `{type: "CVSS_V3", score: "CVSS:3.1/..."}`.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct SeverityEntry {
    #[serde(rename = "type")]
    pub kind: String,
    pub score: String,
}

/// The `bskg` object of a BSKG advisory. Every field absent means unknown.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct BskgData {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cvss: Option<Cvss>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub kev: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub epss: Option<Epss>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub cpe_matches: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub deprecated: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub end_of_life: Option<bool>,
}

/// `bskg.cvss`.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Cvss {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub score: Option<f64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub vector: Option<String>,
}

/// `bskg.epss`.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Epss {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub score: Option<f64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub percentile: Option<f64>,
}

fn clean(s: &mut String, max: usize) {
    if s.chars().any(char::is_control) {
        s.retain(|c| !c.is_control());
    }
    if s.len() > max {
        let mut end = max;
        while !s.is_char_boundary(end) {
            end -= 1;
        }
        s.truncate(end);
    }
}

fn clean_value(v: &mut Value, depth: usize) {
    match v {
        Value::String(s) => clean(s, MAX_TEXT),
        Value::Array(a) => {
            a.truncate(MAX_LIST);
            a.iter_mut().for_each(|x| clean_value(x, depth + 1));
        }
        Value::Object(m) => {
            if depth > 16 {
                m.clear();
                return;
            }
            let entries = std::mem::take(m);
            for (mut k, mut x) in entries {
                clean(&mut k, MAX_NAME);
                clean_value(&mut x, depth + 1);
                m.insert(k, x);
            }
        }
        _ => {}
    }
}

fn in_range(v: Option<f64>, max: f64) -> bool {
    v.is_none_or(|x| x.is_finite() && (0.0..=max).contains(&x))
}

impl Record {
    /// Checks the record against the schema the client relies on.
    pub fn validate(&self) -> Result<(), String> {
        if self.osv.id.trim().is_empty() {
            return Err("advisory with empty id".to_owned());
        }
        for a in &self.osv.affected {
            for r in &a.ranges {
                if !matches!(r.kind.as_str(), "SEMVER" | "ECOSYSTEM" | "GIT") {
                    return Err(format!("{}: unknown range type", self.osv.id));
                }
                for e in &r.events {
                    let set = [&e.introduced, &e.fixed, &e.last_affected, &e.limit]
                        .iter()
                        .filter(|x| x.as_ref().is_some_and(|s| !s.is_empty()))
                        .count();
                    let any = [&e.introduced, &e.fixed, &e.last_affected, &e.limit]
                        .iter()
                        .filter(|x| x.is_some())
                        .count();
                    if set != 1 || any != 1 {
                        return Err(format!("{}: malformed range event", self.osv.id));
                    }
                }
            }
        }
        if let Some(b) = &self.bskg {
            let cvss = b.cvss.as_ref().and_then(|c| c.score);
            let (eps, pct) = b
                .epss
                .as_ref()
                .map_or((None, None), |e| (e.score, e.percentile));
            if !in_range(cvss, 10.0) || !in_range(eps, 1.0) || !in_range(pct, 1.0) {
                return Err(format!("{}: score out of range", self.osv.id));
            }
        }
        if self.osv.aliases.len() > MAX_LIST || self.osv.affected.len() > MAX_LIST {
            return Err(format!("{}: too many entries", self.osv.id));
        }
        Ok(())
    }

    /// Strips control characters and truncates every string.
    pub fn sanitize(&mut self) {
        clean(&mut self.osv.id, MAX_ID);
        self.osv.aliases.iter_mut().for_each(|s| clean(s, MAX_ID));
        if let Some(w) = &mut self.osv.withdrawn {
            clean(w, MAX_ID);
        }
        for a in &mut self.osv.affected {
            if let Some(p) = &mut a.package {
                clean(&mut p.ecosystem, MAX_NAME);
                clean(&mut p.name, MAX_NAME);
            }
            a.versions.iter_mut().for_each(|s| clean(s, MAX_ID));
            for e in a.ranges.iter_mut().flat_map(|r| r.events.iter_mut()) {
                for s in [
                    &mut e.introduced,
                    &mut e.fixed,
                    &mut e.last_affected,
                    &mut e.limit,
                ]
                .into_iter()
                .flatten()
                {
                    clean(s, MAX_ID);
                }
            }
        }
        clean(&mut self.summary, MAX_TEXT);
        for s in &mut self.severity {
            clean(&mut s.kind, MAX_ID);
            clean(&mut s.score, MAX_NAME);
        }
        if let Some(v) = &mut self.database_specific {
            clean_value(v, 0);
        }
        if let Some(b) = &mut self.bskg {
            if let Some(v) = b.cvss.as_mut().and_then(|c| c.vector.as_mut()) {
                clean(v, MAX_NAME);
            }
            b.cpe_matches.iter_mut().for_each(|s| clean(s, MAX_NAME));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn parse(s: &str) -> Record {
        serde_json::from_str(s).unwrap()
    }

    #[test]
    fn absent_bskg_fields_stay_absent_through_a_round_trip() {
        let r = parse(r#"{"id":"X-1","bskg":{"cvss":{"score":7.5}}}"#);
        let back: Record = serde_json::from_str(&serde_json::to_string(&r).unwrap()).unwrap();
        let b = back.bskg.unwrap();
        assert_eq!(b.kev, None);
        assert_eq!(b.epss, None);
        assert_eq!(b.cvss.unwrap().score, Some(7.5));
    }

    #[test]
    fn validation_rejects_bad_records() {
        assert!(parse(r#"{"id":""}"#).validate().is_err());
        let two = r#"{"id":"A","affected":[{"ranges":[{"type":"SEMVER","events":[{"introduced":"0","fixed":"1"}]}]}]}"#;
        assert!(parse(two).validate().is_err());
        let kind = r#"{"id":"A","affected":[{"ranges":[{"type":"WAT","events":[]}]}]}"#;
        assert!(parse(kind).validate().is_err());
        assert!(
            parse(r#"{"id":"A","bskg":{"epss":{"score":1.5}}}"#)
                .validate()
                .is_err()
        );
        assert!(parse(r#"{"id":"A"}"#).validate().is_ok());
    }

    #[test]
    fn sanitize_strips_control_characters_and_truncates() {
        let mut r = parse(r#"{"id":"A\u001b[31m-1","summary":"x\ny"}"#);
        r.summary.push_str(&"z".repeat(10_000));
        r.sanitize();
        assert_eq!(r.osv.id, "A[31m-1");
        assert!(r.summary.starts_with("xy"));
        assert_eq!(r.summary.len(), MAX_TEXT);
    }
}
