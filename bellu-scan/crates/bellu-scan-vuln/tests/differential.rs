//! Differential check of the comparers against the ordered-pair lists of
//! osv-scalibr `semantic/testdata`. Benchmark time only: the lists are read from
//! the reference checkout and are never copied into this repository.
//!
//! Run: `cargo test -p bellu-scan-vuln --test differential -- --ignored --nocapture`
//! The checkout is `$SCANNER_REF` or `~/scanner-ref`.

use std::cmp::Ordering;
use std::path::PathBuf;

use bellu_scan_vuln::Scheme;

fn root() -> PathBuf {
    std::env::var_os("SCANNER_REF").map_or_else(
        || PathBuf::from(std::env::var_os("HOME").unwrap_or_default()).join("scanner-ref"),
        PathBuf::from,
    )
}

fn max_shown() -> usize {
    std::env::var("DIFF_MAX")
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(15)
}

#[derive(Default)]
struct Tally {
    pairs: usize,
    agree: usize,
    unparsed: usize,
    disagree: Vec<String>,
}

fn run_file(scheme: Scheme, file: &str) -> Option<Tally> {
    let path = root().join("osv-scalibr/semantic/testdata").join(file);
    let text = std::fs::read_to_string(path).ok()?;
    let mut t = Tally::default();
    for line in text.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') || line.starts_with("//") {
            continue;
        }
        let (a, op, b) = {
            let mut it = line.splitn(3, ' ');
            (it.next()?, it.next()?, it.next()?)
        };
        let want = match op {
            "<" => Ordering::Less,
            ">" => Ordering::Greater,
            "=" => Ordering::Equal,
            _ => continue,
        };
        t.pairs += 1;
        let (Ok(pa), Ok(pb)) = (scheme.parse(a), scheme.parse(b.trim())) else {
            t.unparsed += 1;
            continue;
        };
        if pa.cmp(&pb) == want {
            t.agree += 1;
        } else if t.disagree.len() < max_shown() {
            t.disagree.push(line.to_string());
        }
    }
    Some(t)
}

#[test]
#[ignore = "reads the reference checkout; run at benchmark time"]
fn comparers_against_reference_pairs() {
    let cases = [
        (Scheme::Semver, "semver-versions.txt"),
        (Scheme::Pep440, "pypi-versions.txt"),
        (Scheme::Pep440, "pypi-versions-generated.txt"),
        (Scheme::Maven, "maven-versions.txt"),
        (Scheme::Maven, "maven-versions-generated.txt"),
        (Scheme::RubyGems, "rubygems-versions.txt"),
        (Scheme::RubyGems, "rubygems-versions-generated.txt"),
        (Scheme::NuGet, "nuget-versions.txt"),
        (Scheme::Packagist, "packagist-versions.txt"),
        (Scheme::Packagist, "packagist-versions-generated.txt"),
        (Scheme::Pub, "pub-versions.txt"),
        (Scheme::Deb, "debian-versions.txt"),
        (Scheme::Deb, "debian-versions-generated.txt"),
        (Scheme::Rpm, "redhat-versions.txt"),
        (Scheme::Apk, "alpine-versions.txt"),
        (Scheme::Apk, "alpine-versions-generated.txt"),
    ];
    for (scheme, file) in cases {
        let Some(t) = run_file(scheme, file) else {
            println!("{file}: not found, skipped");
            continue;
        };
        println!(
            "{file}: pairs={} agree={} unparsed={} disagree={}",
            t.pairs,
            t.agree,
            t.unparsed,
            t.pairs - t.agree - t.unparsed
        );
        for d in &t.disagree {
            println!("    {d}");
        }
    }
}

/// CVSS v4.0 scores against a reference list: `$CVSS4_REF` names a file of
/// `vector<TAB>score` lines produced by the reference scorer (the go-cvss
/// module grype and osv-scanner embed). The list is generated at benchmark
/// time and never stored in this repository.
///
/// Our scorer repeats the floating point steps of the FIRST calculator; the
/// go-cvss module counts distances in integers. The two differ only on a
/// score whose exact value ends in 5 in the second decimal (a tie), where
/// floating point noise decides the rounding, so a difference of 0.1 is
/// reported and tolerated; anything larger fails.
#[test]
#[ignore = "reads a generated reference list; run at benchmark time"]
fn cvss4_against_reference_scores() {
    use bellu_scan_vuln::cvss::{Scored, base_score};
    let Some(path) = std::env::var_os("CVSS4_REF") else {
        eprintln!("CVSS4_REF not set; skipped");
        return;
    };
    let text = std::fs::read_to_string(path).expect("CVSS4_REF readable");
    let (mut total, mut ties, mut differ) = (0_usize, Vec::new(), Vec::new());
    for line in text.lines() {
        let Some((vector, want)) = line.split_once('\t') else {
            continue;
        };
        let want: f64 = want.trim().parse().expect("score");
        total += 1;
        match base_score(vector) {
            Scored::Score(got) if (got - want).abs() < 1e-9 => {}
            Scored::Score(got) if (got - want).abs() < 0.1 + 1e-9 => {
                ties.push(format!("{vector}: ours {got}, reference {want}"));
            }
            other => differ.push(format!("{vector}: ours {other:?}, reference {want}")),
        }
    }
    eprintln!(
        "cvss4: {total} vectors, {} rounding ties differ by 0.1, {} differ more",
        ties.len(),
        differ.len()
    );
    for d in ties.iter().chain(&differ).take(max_shown()) {
        eprintln!("  {d}");
    }
    assert!(differ.is_empty());
}
