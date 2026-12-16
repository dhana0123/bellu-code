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

pub mod prefill;

/// The label space shared by bellu-scan and the reference tools.
///
/// A location is a project-relative file and a 1-based line; a package is a
/// name and version pair (SBOM comparison).
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum Key {
    Loc {
        file: String,
        line: u32,
    },
    Pkg {
        name: String,
        version: String,
    },
    /// A vulnerability of a package version. `ids` holds the advisory id and
    /// its aliases (sorted), so tools that report the GHSA id and tools that
    /// report the CVE id agree on one key.
    Vuln {
        name: String,
        version: String,
        ids: Vec<String>,
    },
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
    pub fn vuln<S: AsRef<str>>(name: &str, version: &str, ids: &[S]) -> Self {
        let mut ids: Vec<String> = ids.iter().map(|i| i.as_ref().to_owned()).collect();
        ids.sort();
        ids.dedup();
        Key::Vuln {
            name: name.to_owned(),
            version: version.to_owned(),
            ids,
        }
    }
    /// Whether two keys denote the same thing. Vulnerabilities match when the
    /// package and version agree and the id sets overlap; every other key
    /// matches only when equal.
    pub fn matches(&self, other: &Key) -> bool {
        match (self, other) {
            (
                Key::Vuln {
                    name: n1,
                    version: v1,
                    ids: i1,
                },
                Key::Vuln {
                    name: n2,
                    version: v2,
                    ids: i2,
                },
            ) => n1 == n2 && bare(v1) == bare(v2) && i1.iter().any(|i| i2.contains(i)),
            _ => self == other,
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
            Key::Vuln { name, version, ids } => write!(f, "{name}@{version} {}", ids.join("/")),
        }
    }
}

/// A version without a leading `v` (Go modules are written both ways).
fn bare(v: &str) -> &str {
    v.strip_prefix('v').unwrap_or(v)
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
    #[serde(default)]
    ids: Vec<String>,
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
                (None, None, Some(name), Some(version)) if l.ids.is_empty() => {
                    vec![Key::pkg(name, version)]
                }
                (None, None, Some(name), Some(version)) => vec![Key::vuln(name, version, &l.ids)],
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
            .filter(|(_, l)| l.accepts.iter().any(|a| a.matches(k)))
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
    } else if engine == "vuln" {
        for f in v["findings"].as_array().into_iter().flatten() {
            let d = &f["details"];
            let (Some(id), Some(name), Some(ver)) = (
                d["advisory_id"].as_str(),
                purl_name(d["purl"].as_str().unwrap_or("")),
                d["installed_version"].as_str(),
            ) else {
                continue;
            };
            let mut ids = vec![id.to_owned()];
            ids.extend(strings(&d["aliases"]));
            out.insert(Key::vuln(&name, ver, &ids));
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

fn strings(v: &Value) -> Vec<String> {
    v.as_array()
        .into_iter()
        .flatten()
        .filter_map(|s| s.as_str().map(str::to_owned))
        .collect()
}

/// The package name of a purl, with the namespace and without the version
/// and qualifiers: `pkg:golang/golang.org/x/text@v0.3.7` gives
/// `golang.org/x/text`. `%40` is read back as `@`.
fn purl_name(purl: &str) -> Option<String> {
    let rest = purl.strip_prefix("pkg:")?;
    let rest = rest.split(['?', '#']).next()?;
    let (path, _) = rest.rsplit_once('@')?;
    let (_, name) = path.split_once('/')?;
    Some(name.replace("%40", "@"))
}

/// grype `-o json`: `matches[]` with the artifact and the vulnerability,
/// plus `relatedVulnerabilities` as aliases.
pub fn parse_grype(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    Ok(v["matches"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|m| {
            let mut ids = vec![m["vulnerability"]["id"].as_str()?.to_owned()];
            for r in m["relatedVulnerabilities"].as_array().into_iter().flatten() {
                ids.extend(r["id"].as_str().map(str::to_owned));
            }
            Some(Key::vuln(
                m["artifact"]["name"].as_str()?,
                m["artifact"]["version"].as_str()?,
                &ids,
            ))
        })
        .collect())
}

/// osv-scanner `--format json`: one key per group of aliased advisories of a
/// package (`groups[].ids`, widened with the `aliases` of its records).
pub fn parse_osv_scanner(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    let mut out = BTreeSet::new();
    for r in v["results"].as_array().into_iter().flatten() {
        for p in r["packages"].as_array().into_iter().flatten() {
            let (Some(name), Some(ver)) = (
                p["package"]["name"].as_str(),
                p["package"]["version"].as_str(),
            ) else {
                continue;
            };
            let vulns = p["vulnerabilities"].as_array().cloned().unwrap_or_default();
            let aliases_of = |id: &str| -> Vec<String> {
                vulns
                    .iter()
                    .filter(|x| x["id"].as_str() == Some(id))
                    .flat_map(|x| strings(&x["aliases"]))
                    .collect()
            };
            let groups = p["groups"].as_array().cloned().unwrap_or_default();
            if groups.is_empty() {
                for x in &vulns {
                    if let Some(id) = x["id"].as_str() {
                        let mut ids = vec![id.to_owned()];
                        ids.extend(strings(&x["aliases"]));
                        out.insert(Key::vuln(name, ver, &ids));
                    }
                }
            }
            for g in &groups {
                let mut ids = strings(&g["ids"]);
                let extra: Vec<String> = ids.iter().flat_map(|i| aliases_of(i)).collect();
                ids.extend(extra);
                out.insert(Key::vuln(name, ver, &ids));
            }
        }
    }
    Ok(out)
}

/// trivy `fs --format json --list-all-pkgs`: `Results[].Packages[]`.
pub fn parse_trivy_packages(text: &str) -> Result<BTreeSet<Key>, String> {
    let v = parse(text)?;
    Ok(v["Results"]
        .as_array()
        .into_iter()
        .flatten()
        .flat_map(|r| r["Packages"].as_array().into_iter().flatten())
        .filter_map(|p| Some(Key::pkg(p["Name"].as_str()?, p["Version"].as_str()?)))
        .collect())
}

/// Lowercase names with `_` and `.` read as `-`, and a leading `v` dropped
/// from versions, so spelling conventions alone do not count as a difference.
pub fn normalize_pkg(k: &Key) -> Key {
    match k {
        Key::Pkg { name, version } => Key::Pkg {
            name: name.to_lowercase().replace(['_', '.'], "-"),
            version: version.strip_prefix('v').unwrap_or(version).to_owned(),
        },
        other => other.clone(),
    }
}

/// How much two package sets agree: `common / union`, as a percentage with
/// one decimal. Two empty sets agree fully.
#[derive(Debug, Clone, PartialEq, Serialize)]
pub struct Agreement {
    pub common: usize,
    pub only_a: Vec<String>,
    pub only_b: Vec<String>,
    pub percent: f64,
}

pub fn agreement(a: &BTreeSet<Key>, b: &BTreeSet<Key>) -> Agreement {
    let only_a: Vec<String> = a.difference(b).map(Key::to_string).collect();
    let only_b: Vec<String> = b.difference(a).map(Key::to_string).collect();
    let common = a.intersection(b).count();
    let union = common + only_a.len() + only_b.len();
    let percent = if union == 0 {
        100.0
    } else {
        ((common as f64 / union as f64) * 1000.0).round() / 10.0
    };
    Agreement {
        common,
        only_a,
        only_b,
        percent,
    }
}

/// The keys reported by exactly one tool, as `(tool, key)` pairs for manual
/// review (Requirement 39.8). Vulnerability keys match by overlapping ids.
pub fn single_tool(by_tool: &[(String, BTreeSet<Key>)]) -> Vec<(&str, &Key)> {
    let mut out = Vec::new();
    for (i, (tool, keys)) in by_tool.iter().enumerate() {
        for k in keys {
            let elsewhere = by_tool
                .iter()
                .enumerate()
                .any(|(j, (_, other))| j != i && other.iter().any(|o| o.matches(k)));
            if !elsewhere {
                out.push((tool.as_str(), k));
            }
        }
    }
    out
}

#[cfg(test)]
mod tests;
