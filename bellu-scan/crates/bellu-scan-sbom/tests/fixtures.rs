//! Req 11.11: every fixture directory under `tests/fixtures/` holds the input
//! file(s) and an `expected.txt` with the exact packages and edges.
//!
//! `expected.txt` lines:
//! - `main <path>`: the file to parse, relative to the fixture directory
//! - `pkg <name> <version|-> <relationship> <tags,comma|->`
//! - `edge <name@version> <name@version>`
//! - `warn <n>`: exact number of parser warnings (default 0)
//! - `error`: the parse reports an error (default: none)
use std::collections::BTreeSet;
use std::fs;
use std::path::Path;

use bellu_scan_finding::Relationship;
use bellu_scan_sbom::{ParseCtx, Parsed, Purl, detect, parse_file};

fn rel(r: Relationship) -> &'static str {
    match r {
        Relationship::Direct => "direct",
        Relationship::Transitive => "transitive",
        Relationship::Unknown => "unknown",
    }
}

fn actual(parsed: &Parsed) -> (BTreeSet<String>, BTreeSet<String>) {
    let mut pkgs = BTreeSet::new();
    let mut by_purl = std::collections::HashMap::new();
    for p in &parsed.packages {
        let v = if p.version.is_empty() {
            "-"
        } else {
            &p.version
        };
        let tags = if p.tags.is_empty() {
            "-".to_owned()
        } else {
            p.tags.join(",")
        };
        pkgs.insert(format!("pkg {} {v} {} {tags}", p.name, rel(p.relationship)));
        // Req 12.9: the purl parses back to the same name, version, ecosystem.
        let parsed = Purl::parse(&p.purl).unwrap_or_else(|e| panic!("{}: {e}", p.purl));
        assert_eq!(parsed.full_name(), p.name, "{}", p.purl);
        assert_eq!(parsed.version().unwrap_or(""), p.version, "{}", p.purl);
        assert_eq!(parsed.ty(), p.ecosystem, "{}", p.purl);
        by_purl.insert(p.purl.clone(), format!("{}@{}", p.name, p.version));
    }
    let edges = parsed
        .dependencies
        .iter()
        .map(|d| format!("edge {} {}", by_purl[&d.from], by_purl[&d.to]))
        .collect();
    (pkgs, edges)
}

fn run_fixture(dir: &Path) -> Result<(), String> {
    let expected = fs::read_to_string(dir.join("expected.txt")).map_err(|e| e.to_string())?;
    let mut main = None;
    let mut pkgs = BTreeSet::new();
    let mut edges = BTreeSet::new();
    let mut warns = 0usize;
    let mut want_error = false;
    for line in expected.lines().filter(|l| !l.trim().is_empty()) {
        if let Some(m) = line.strip_prefix("main ") {
            main = Some(m.trim().to_owned());
        } else if line.starts_with("pkg ") {
            pkgs.insert(line.to_owned());
        } else if line.starts_with("edge ") {
            edges.insert(line.to_owned());
        } else if let Some(n) = line.strip_prefix("warn ") {
            warns = n.trim().parse().map_err(|_| "bad warn count".to_owned())?;
        } else if line.trim() == "error" {
            want_error = true;
        } else {
            return Err(format!("unknown expected line {line:?}"));
        }
    }
    let main = main.ok_or("no `main` line")?;
    let content = fs::read(dir.join(&main)).map_err(|e| e.to_string())?;
    let format = detect(&main, true).ok_or_else(|| format!("{main} has no format"))?;
    let ctx = ParseCtx {
        path: &main,
        root: Some(dir),
        max_file_size: 2 * 1024 * 1024,
    };
    let parsed = parse_file(format, &content, &ctx);
    let (got_pkgs, got_edges) = actual(&parsed);
    let mut problems = Vec::new();
    if got_pkgs != pkgs {
        problems.push(format!(
            "packages differ\n  missing: {:?}\n  extra: {:?}",
            pkgs.difference(&got_pkgs).collect::<Vec<_>>(),
            got_pkgs.difference(&pkgs).collect::<Vec<_>>()
        ));
    }
    if got_edges != edges {
        problems.push(format!(
            "edges differ\n  missing: {:?}\n  extra: {:?}",
            edges.difference(&got_edges).collect::<Vec<_>>(),
            got_edges.difference(&edges).collect::<Vec<_>>()
        ));
    }
    if parsed.warnings.len() != warns {
        problems.push(format!("warnings: {:?}, want {warns}", parsed.warnings));
    }
    if parsed.error.is_some() != want_error {
        problems.push(format!(
            "error: {:?}, want error={want_error}",
            parsed.error
        ));
    }
    if problems.is_empty() {
        Ok(())
    } else {
        Err(problems.join("\n"))
    }
}

#[test]
fn every_fixture_matches_its_expected_output() {
    let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures");
    let mut failures = Vec::new();
    let mut count = 0;
    let mut dirs: Vec<_> = fs::read_dir(&root)
        .unwrap()
        .filter_map(Result::ok)
        .filter(|e| e.path().is_dir())
        .collect();
    dirs.sort_by_key(fs::DirEntry::file_name);
    for d in dirs {
        count += 1;
        if let Err(e) = run_fixture(&d.path()) {
            failures.push(format!("{}: {e}", d.file_name().to_string_lossy()));
        }
    }
    assert!(count >= 30, "only {count} fixtures found");
    assert!(failures.is_empty(), "\n{}", failures.join("\n\n"));
}

#[test]
fn every_text_fixture_survives_truncation() {
    // Req 11.8: any prefix of a fixture parses without panic, and the
    // packages it returns are a subset of the full result (by name).
    let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures");
    for d in fs::read_dir(&root).unwrap().filter_map(Result::ok) {
        let dir = d.path();
        let Ok(expected) = fs::read_to_string(dir.join("expected.txt")) else {
            continue;
        };
        let Some(main) = expected.lines().find_map(|l| l.strip_prefix("main ")) else {
            continue;
        };
        let main = main.trim();
        // A cut go.mod can lose its `go` directive and then merge go.sum, so
        // it is not prefix-consistent by design.
        if main == "go.mod" {
            continue;
        }
        let Ok(content) = fs::read(dir.join(main)) else {
            continue;
        };
        let Some(format) = detect(main, true) else {
            continue;
        };
        let ctx = ParseCtx {
            path: main,
            root: Some(&dir),
            max_file_size: 2 * 1024 * 1024,
        };
        let full = parse_file(format, &content, &ctx);
        let names: BTreeSet<_> = full.packages.iter().map(|p| p.name.clone()).collect();
        // Structured formats are cut anywhere. Line formats are cut at line
        // ends: a cut inside the last line is indistinguishable from a
        // shorter valid line.
        let structured = [".json", ".toml", ".xml", ".csproj", ".config", ".yaml"]
            .iter()
            .any(|e| main.ends_with(e))
            || [
                "Cargo.lock",
                "poetry.lock",
                "uv.lock",
                "bun.lock",
                "composer.lock",
                "Pipfile.lock",
            ]
            .iter()
            .any(|n| main.ends_with(n));
        let step = (content.len() / 64).max(1);
        let cuts: Vec<usize> = if structured {
            (0..content.len()).step_by(step).collect()
        } else {
            (0..content.len())
                .filter(|i| *i == 0 || content[*i - 1] == b'\n')
                .collect()
        };
        for cut in cuts {
            let part = parse_file(format, &content[..cut], &ctx);
            for p in &part.packages {
                assert!(
                    names.contains(&p.name) || full.error.is_some(),
                    "{main} cut at {cut}: unexpected package {}",
                    p.name
                );
            }
        }
    }
}
