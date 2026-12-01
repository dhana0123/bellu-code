//! Benchmark_Suite scoring and reference-tool output parsers (Requirement 39).
//!
//! Everything here is pure: labels, keys, scoring and parsing of the JSON that
//! external reference tools print. Running processes and writing reports is
//! the job of `main.rs`. Reference tools are only ever run as subprocesses;
//! nothing from them is linked or vendored (Requirement 39.3).
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::BTreeSet;
use std::fmt;

/// The label space shared by bellu-scan and the reference tools.
///
/// A location is a project-relative file and a 1-based line; a package is a
/// name and version pair (SBOM comparison).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Key {
    Loc { file: String, line: u32 },
    Pkg { name: String, version: String },
}

impl Key {
    pub fn loc(file: &str, line: u32) -> Self {
        Key::Loc {
            file: normalize_path(file),
            line,
        }
    }
    pub fn pkg(name: &str, version: &str) -> Self {
        Key::Pkg {
            name: name.to_owned(),
            version: version.to_owned(),
        }
    }
    /// Prefix the file of a location with its project folder.
    pub fn in_project(self, project: &str) -> Self {
        match self {
            Key::Loc { file, line } => Key::Loc {
                file: format!("{project}/{file}"),
                line,
            },
            other => other,
        }
    }
}

impl fmt::Display for Key {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Key::Loc { file, line } => write!(f, "{file}:{line}"),
            Key::Pkg { name, version } => write!(f, "{name}@{version}"),
        }
    }
}

/// Strip `./` prefixes and use `/` separators.
pub fn normalize_path(p: &str) -> String {
    let mut s = p.replace('\\', "/");
    while let Some(rest) = s.strip_prefix("./") {
        s = rest.to_owned();
    }
    s
}

#[derive(Debug, Deserialize)]
struct RawLabel {
    class: String,
    file: Option<String>,
    line: Option<u32>,
    #[serde(default)]
    alt_lines: Vec<u32>,
    name: Option<String>,
    version: Option<String>,
}

#[derive(Debug, Deserialize)]
struct RawExpected {
    labels: Vec<RawLabel>,
}

/// A hand-labelled true positive; any key in `accepts` satisfies it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Label {
    pub class: String,
    pub accepts: Vec<Key>,
}

impl Label {
    pub fn describe(&self) -> String {
        let first = self.accepts.first().map(Key::to_string).unwrap_or_default();
        format!("{} {}", self.class, first)
    }
}

/// Parse an `expected.json` of one fixture project.
pub fn parse_expected(text: &str, project: &str) -> Result<Vec<Label>, String> {
    let raw: RawExpected = serde_json::from_str(text).map_err(|e| e.to_string())?;
    raw.labels
        .into_iter()
        .map(|l| {
            let accepts = match (&l.file, l.line, &l.name, &l.version) {
                (Some(file), Some(line), None, None) => std::iter::once(line)
                    .chain(l.alt_lines.iter().copied())
                    .map(|n| Key::loc(file, n).in_project(project))
                    .collect(),
                (None, None, Some(name), Some(version)) => vec![Key::pkg(name, version)],
                _ => {
                    return Err(format!(
                        "label `{}` needs file+line or name+version",
                        l.class
                    ));
                }
            };
            Ok(Label {
                class: l.class,
                accepts,
            })
        })
        .collect()
}

/// Score of one tool on one engine's labels.
#[derive(Debug, Clone, Default, PartialEq, Serialize)]
pub struct Score {
    pub labels: usize,
    pub matched: usize,
    pub found: usize,
    pub true_found: usize,
    pub recall: f64,
    pub precision: f64,
    /// Indices of the labels this tool found.
    #[serde(skip)]
    pub matched_labels: BTreeSet<usize>,
    /// Keys the tool reported that satisfy no label.
    #[serde(skip)]
    pub extra: Vec<Key>,
}

fn ratio(n: usize, d: usize) -> f64 {
    if d == 0 {
        1.0
    } else {
        ((n as f64 / d as f64) * 10_000.0).round() / 10_000.0
    }
}

/// Recall is the share of labels found; precision is the share of distinct
/// reported keys that satisfy a label.
pub fn score(labels: &[Label], found: &BTreeSet<Key>) -> Score {
    let mut matched_labels = BTreeSet::new();
    let mut extra = Vec::new();
    let mut true_found = 0;
    for k in found {
        let hits: Vec<usize> = labels
            .iter()
            .enumerate()
            .filter(|(_, l)| l.accepts.contains(k))
            .map(|(i, _)| i)
            .collect();
        if hits.is_empty() {
            extra.push(k.clone());
        } else {
            true_found += 1;
            matched_labels.extend(hits);
        }
    }
    Score {
        labels: labels.len(),
        matched: matched_labels.len(),
        found: found.len(),
        true_found,
        recall: ratio(matched_labels.len(), labels.len()),
        precision: ratio(true_found, found.len()),
        matched_labels,
        extra,
    }
}

/// Labels found by `a` and missed by `b`.
pub fn only_in<'a>(labels: &'a [Label], a: &Score, b: &Score) -> Vec<&'a Label> {
    a.matched_labels
        .difference(&b.matched_labels)
        .map(|&i| &labels[i])
        .collect()
}

/// Recorded minimum quality per engine (`bench/thresholds.json`).
#[derive(Debug, Clone, Copy, Deserialize, Serialize, PartialEq)]
pub struct Threshold {
    pub min_recall: f64,
    pub min_precision: f64,
}

/// Failures of `--check`: one line per engine metric below its threshold,
/// allowing `tolerance_points` percentage points (Requirement 39.6).
pub fn check_threshold(
    engine: &str,
    s: &Score,
    t: &Threshold,
    tolerance_points: f64,
) -> Vec<String> {
    let tol = tolerance_points / 100.0;
    let mut out = Vec::new();
    if s.recall + tol + 1e-9 < t.min_recall {
        out.push(format!(
            "{engine}: recall {:.1}% is below the recorded {:.1}%",
            s.recall * 100.0,
            t.min_recall * 100.0
        ));
    }
    if s.precision + tol + 1e-9 < t.min_precision {
        out.push(format!(
            "{engine}: precision {:.1}% is below the recorded {:.1}%",
            s.precision * 100.0,
            t.min_precision * 100.0
        ));
    }
    out
}

fn as_u32(v: &Value) -> Option<u32> {
    v.as_u64().and_then(|n| u32::try_from(n).ok())
}

fn parse(text: &str) -> Result<Value, String> {
    serde_json::from_str(text).map_err(|e| e.to_string())
}

/// bellu-scan JSON report: package pairs for `sbom`, `(file, start_line)`
/// of each finding for every other engine.
pub fn parse_ours(text: &str, engine: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    let mut out = BTreeSet::new();
    if engine == "sbom" {
        for p in v["packages"].as_array().into_iter().flatten() {
            if let (Some(n), Some(ver)) = (p["name"].as_str(), p["version"].as_str()) {
                out.insert(Key::pkg(n, ver));
            }
        }
    } else {
        for f in v["findings"].as_array().into_iter().flatten() {
            if let (Some(file), Some(line)) = (f["file"].as_str(), as_u32(&f["start_line"])) {
                out.insert(Key::loc(file, line));
            }
        }
    }
    Ok(out)
}

/// gitleaks `--report-format json` (array of leaks).
pub fn parse_gitleaks(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    Ok(v.as_array()
        .into_iter()
        .flatten()
        .filter_map(|l| Some(Key::loc(l["File"].as_str()?, as_u32(&l["StartLine"])?)))
        .collect())
}

/// syft `-o json`: `artifacts[].name/version`.
pub fn parse_syft(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    Ok(v["artifacts"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|a| Some(Key::pkg(a["name"].as_str()?, a["version"].as_str()?)))
        .collect())
}

/// trivy `config --format json`: misconfigurations with a start line.
/// Results without a line cannot be placed and are counted separately.
pub fn parse_trivy_config(text: &str) -> Result<(BTreeSet<Key>, usize), String> {
    let v = parse(text)?;
    let mut keys = BTreeSet::new();
    let mut unlocated = 0;
    for r in v["Results"].as_array().into_iter().flatten() {
        let Some(target) = r["Target"].as_str() else {
            continue;
        };
        for m in r["Misconfigurations"].as_array().into_iter().flatten() {
            match as_u32(&m["CauseMetadata"]["StartLine"]).filter(|n| *n > 0) {
                Some(line) => {
                    keys.insert(Key::loc(target, line));
                }
                None => unlocated += 1,
            }
        }
    }
    Ok((keys, unlocated))
}

/// semgrep `--json`: `results[].path` and `start.line`.
pub fn parse_semgrep(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    Ok(v["results"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|r| Some(Key::loc(r["path"].as_str()?, as_u32(&r["start"]["line"])?)))
        .collect())
}

#[cfg(test)]
mod tests;
