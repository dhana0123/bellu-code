//! Properties 33 and 34 of the bellu-scan design (SBOM_Engine). Property 32
//! is covered by `fixtures.rs` (fixture corpus and truncation).
use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use bellu_scan_config::{IgnoreDate, Settings};
use bellu_scan_core::{Engine, EngineName, Orchestrator, ScanRequest};
use bellu_scan_finding::{Details, Severity};
use bellu_scan_rules::RulePack;
use bellu_scan_sbom::{Purl, SbomEngine};
use proptest::prelude::*;

static N: AtomicU64 = AtomicU64::new(0);

/// A package name in the shape of each ecosystem: (purl type, name).
fn package() -> impl Strategy<Value = (&'static str, String, String)> {
    let seg = "[A-Za-z0-9][A-Za-z0-9._-]{0,8}";
    let ver = "[0-9][0-9A-Za-z.+~_-]{0,8}";
    prop_oneof![
        (seg, ver).prop_map(|(n, v)| ("pypi", n, v)),
        (seg, ver).prop_map(|(n, v)| ("npm", n, v)),
        (seg, seg, ver).prop_map(|(s, n, v)| ("npm", format!("@{s}/{n}"), v)),
        (seg, seg, ver).prop_map(|(g, a, v)| ("maven", format!("{g}:{a}"), v)),
        (seg, seg, seg, ver).prop_map(|(h, o, r, v)| ("golang", format!("{h}.com/{o}/{r}"), v)),
        (seg, ver).prop_map(|(n, v)| ("cargo", n, v)),
        (seg, ver).prop_map(|(n, v)| ("gem", n, v)),
        (seg, seg, ver).prop_map(|(a, b, v)| ("composer", format!("{a}/{b}"), v)),
        (seg, ver).prop_map(|(n, v)| ("nuget", n, v)),
        (seg, ver).prop_map(|(n, v)| ("pub", n, v)),
        (seg, ver).prop_map(|(n, v)| ("hex", n, v)),
        (seg, seg, seg, ver).prop_map(|(h, o, r, v)| ("swift", format!("{h}.com/{o}/{r}"), v)),
        (seg, seg, ver).prop_map(|(o, r, v)| ("github", format!("{o}/{r}"), v)),
        (seg, seg, seg, ver).prop_map(|(a, b, c, v)| (
            "generic",
            format!("registry.terraform.io/{a}/{b}/{c}"),
            v
        )),
        (seg, seg, ver).prop_map(|(o, m, v)| ("huggingface", format!("{o}/{m}"), v)),
        // OS package databases (task 21.44): epochs, tildes and revisions in versions.
        ("[a-z0-9][a-z0-9+.-]{1,8}", "[0-9]:[0-9][0-9a-z.+~-]{0,8}")
            .prop_map(|(n, v)| ("deb", n, v)),
        (seg, "[0-9]:[0-9][0-9a-z._~^-]{0,8}").prop_map(|(n, v)| ("rpm", n, v)),
        (seg, "[0-9][0-9a-z._]{0,6}-r[0-9]").prop_map(|(n, v)| ("apk", n, v)),
        (seg, ver).prop_map(|(n, v)| ("alpm", n, v)),
        (seg, seg, "[0-9][0-9a-z._]{0,6}-r[0-9]").prop_map(|(c, n, v)| (
            "portage",
            format!("{c}/{n}"),
            v
        )),
        (seg, ver).prop_map(|(n, v)| ("nix", n, v)),
        (seg, ver).prop_map(|(n, v)| ("brew", n, v)),
        (seg, ver).prop_map(|(n, v)| ("snap", n, v)),
        (seg, ver).prop_map(|(n, v)| ("flatpak", n, v)),
        (seg, ver).prop_map(|(n, v)| ("winget", n, v)),
        // Characters that need percent-escaping.
        ("[a-z]{1,4}", "[ @#?%a-z]{1,6}", ver).prop_map(|(a, b, v)| ("pypi", format!("{a}{b}"), v)),
    ]
}

proptest! {
    /// Property 33: Purl round trip.
    ///
    /// **Validates: Requirements 12.4, 12.9**
    #[test]
    fn prop33_purl_round_trip((ty, name, version) in package()) {
        let built = Purl::new(ty, &name, Some(&version));
        prop_assume!(built.is_some());
        let built = built.unwrap();
        let text = built.to_string();
        let parsed = Purl::parse(&text).unwrap();
        prop_assert_eq!(parsed.ty(), ty);
        prop_assert_eq!(parsed.full_name(), built.full_name());
        prop_assert_eq!(parsed.version(), Some(version.as_str()));
        prop_assert_eq!(&parsed, &built);
        prop_assert_eq!(parsed.to_string(), text);
    }
}

proptest! {
    // Each case runs a full scan, so keep the case count low.
    #![proptest_config(ProptestConfig::with_cases(12))]

    /// Property 34: one `sbom.package` info Finding per distinct
    /// (source file, purl), however often a package repeats.
    ///
    /// **Validates: Requirements 13.1, 13.2, 13.3, 13.4, 13.5, 13.6**
    #[test]
    fn prop34_one_finding_per_file_and_purl(
        files in proptest::collection::vec(
            proptest::collection::vec((0usize..3, 0usize..2), 0..8),
            1..4,
        ),
    ) {
        let names = ["a", "b", "c"];
        let versions = ["1.0", "2.0"];
        let root: PathBuf = std::env::temp_dir().join(format!(
            "bellu-sbom-prop-{}-{}", std::process::id(), N.fetch_add(1, Ordering::Relaxed)));
        let _ = std::fs::remove_dir_all(&root);
        let mut want: BTreeSet<(String, String)> = BTreeSet::new();
        let mut occurrences = 0usize;
        for (i, lines) in files.iter().enumerate() {
            let rel = format!("d{i}/requirements.txt");
            std::fs::create_dir_all(root.join(format!("d{i}"))).unwrap();
            let body: String = lines.iter()
                .map(|(n, v)| format!("{}=={}\n", names[*n], versions[*v]))
                .collect();
            std::fs::write(root.join(&rel), body).unwrap();
            for (n, v) in lines {
                occurrences += 1;
                want.insert((rel.clone(), format!("pkg:pypi/{}@{}", names[*n], versions[*v])));
            }
        }
        let mut settings = Settings::defaults(None);
        settings.engines = [EngineName::Sbom].into_iter().collect();
        let req = ScanRequest {
            target: root.clone(),
            settings,
            threads: None,
            fail_on: None,
            rules: Arc::new(RulePack::builtin().unwrap()),
            ignore_file: None,
            cache: None,
            tool_version: "0.0.0-test".into(),
            today: IgnoreDate::new(2025, 1, 1).unwrap(),
        };
        let out = Orchestrator::new(vec![Arc::new(SbomEngine) as Arc<dyn Engine>])
            .run(req)
            .unwrap();
        let _ = std::fs::remove_dir_all(&root);
        let mut got = Vec::new();
        for f in &out.report.findings {
            prop_assert_eq!(f.rule_id(), "sbom.package");
            prop_assert_eq!(f.severity(), Severity::Info);
            let Details::Sbom(s) = f.details() else {
                return Err(TestCaseError::fail("not an sbom finding"));
            };
            got.push((f.file().to_string(), s.purl.clone()));
        }
        // Exactly one Finding per distinct pair: no duplicates, none missing.
        let distinct: BTreeSet<_> = got.iter().cloned().collect();
        prop_assert_eq!(got.len(), distinct.len());
        prop_assert_eq!(distinct, want);
        prop_assert!(out.report.findings.len() <= occurrences);
    }
}
