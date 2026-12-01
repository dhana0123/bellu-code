//! Property tests for the Secrets_Engine (task 9.4; Properties 25, 26, 27,
//! 28 and 47). Property 16 (no leakage across every output) runs through the
//! CLI in `bellu-scan-cli`.
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, Budget, BufferSink, Engine, NetPolicy, ScanContext};
use bellu_scan_finding::{Details, RelPath};
use bellu_scan_rules::{LoadOptions, Rule, RulePack};
use bellu_scan_secrets::{CompiledRule, SecretsEngine, entropy};
use bellu_scan_walker::{FileInput, FileMeta};
use proptest::prelude::*;

fn context(pack: RulePack) -> ScanContext {
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: PathBuf::from("."),
    }
}

fn file(path: &str, text: &str) -> FileInput {
    FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: text.len() as u64,
            binary: false,
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    }
}

fn scan(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let engine = SecretsEngine::new();
    engine.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    engine
        .scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
        .unwrap();
    sink
}

/// A rule directory of generated rules, removed on drop.
struct TempRules(PathBuf);

impl TempRules {
    fn new(rules: &[(String, String)]) -> TempRules {
        static N: AtomicUsize = AtomicUsize::new(0);
        let dir = std::env::temp_dir().join(format!(
            "bellu-scan-secrets-props-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        for (name, text) in rules {
            fs::write(dir.join(name), text).unwrap();
        }
        TempRules(dir)
    }

    fn pack(&self) -> RulePack {
        RulePack::load(&LoadOptions {
            skip_builtin: true,
            user_dir: Some(self.0.clone()),
            ..LoadOptions::default()
        })
        .unwrap_or_else(|e| panic!("{e}"))
    }
}

impl Drop for TempRules {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn rule(id: &str, extra: &str, regex: &str, keywords: &str) -> String {
    format!(
        "id: {id}\ntitle: Test token\nseverity: high\nauthor: t\nsource: bellu-code-team\n\
         keywords: [{keywords}]\nregex: '{regex}'\nsecret_group: 1\n{extra}\
         examples:\n  positive: ['x']\n  negative: ['y']\n"
    )
}

/// `(rule_id, start_line)` of the findings of rules with `prefix`, sorted.
fn found(sink: &BufferSink, prefix: &str) -> Vec<(String, u32)> {
    let mut v: Vec<_> = sink
        .findings
        .iter()
        .filter(|f| f.finding.rule_id().starts_with(prefix))
        .map(|f| (f.finding.rule_id().to_owned(), f.finding.start_line()))
        .collect();
    v.sort();
    v
}

fn line_of(text: &str, offset: usize) -> u32 {
    u32::try_from(text[..offset].matches('\n').count() + 1).unwrap()
}

// ------------------------------------------------------------ Property 25

const KEYWORDS: [&str; 5] = ["alpha", "bravo", "charlie", "delta", "echo"];

/// One token of generated file content.
fn token(rules: usize) -> impl Strategy<Value = String> {
    prop_oneof![
        // A keyword in random ASCII case.
        (prop::sample::select(KEYWORDS.to_vec()), any::<u64>()).prop_map(|(k, bits)| {
            k.chars()
                .enumerate()
                .map(|(i, c)| {
                    if bits >> i & 1 == 1 {
                        c.to_ascii_uppercase()
                    } else {
                        c
                    }
                })
                .collect()
        }),
        // A value that the regex of rule `i` matches.
        (0..rules, "[a-z0-9]{10}").prop_map(|(i, v)| format!("r{i}_{v}")),
        "[a-z]{1,8}",
        Just("\n".to_owned()),
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    // Feature: bellu-scan, Property 25: Secret keyword prefilter equivalence
    /// **Validates: Requirements 8.4**
    ///
    /// The Engine (one aho-corasick automaton over all keywords) reports the
    /// same matches as running each rule's regex directly, restricted to the
    /// rules whose keyword occurs in the text (ASCII case-insensitive). Rule
    /// regexes use distinct prefixes, so no overlap resolution is involved.
    #[test]
    fn keyword_prefilter_equivalence(
        keywords in prop::sample::subsequence(KEYWORDS.to_vec(), 1..5)
            .prop_shuffle(),
        tokens in prop::collection::vec(token(4), 0..40),
    ) {
        let text: String = tokens
            .iter()
            .map(|t| if t == "\n" { t.clone() } else { format!("{t} ") })
            .collect();
        let files: Vec<(String, String)> = keywords
            .iter()
            .enumerate()
            .map(|(i, kw)| {
                (format!("r{i}.yml"), rule(&format!("secrets.p.r{i}"), "", &format!("\\b(r{i}_[a-z0-9]{{10}})\\b"), kw))
            })
            .collect();
        let t = TempRules::new(&files);
        let pack = t.pack();
        let low = text.to_ascii_lowercase();
        let mut want: Vec<(String, u32)> = Vec::new();
        for loaded in pack.rules() {
            let Rule::Secrets(r) = &loaded.rule else { continue };
            if !r.keywords.iter().any(|k| low.contains(&k.to_ascii_lowercase())) {
                continue;
            }
            let compiled = CompiledRule::new(r).unwrap();
            for c in compiled.candidates(&text, || false).0 {
                want.push((r.id.clone(), line_of(&text, c.match_start)));
            }
        }
        want.sort();
        let ctx = context(pack);
        let got = found(&scan(&ctx, &file("a.txt", &text)), "secrets.p.");
        prop_assert_eq!(got, want);
    }
}

// ------------------------------------------------------------ Property 26

const PLACEHOLDERS: [&str; 4] = ["example", "changeme", "xxxx", "your_api_key_here"];

fn random_case(s: &str, bits: u64) -> String {
    s.chars()
        .enumerate()
        .map(|(i, c)| {
            if bits >> (i % 64) & 1 == 1 {
                c.to_ascii_uppercase()
            } else {
                c
            }
        })
        .collect()
}

#[derive(Debug, Clone)]
struct Filters {
    entropy: Option<f64>,
    stopword: Option<String>,
    allow_prefix: Option<String>,
    allow_path: bool,
}

prop_compose! {
    fn filters()(
        entropy in prop::option::of(prop::sample::select(vec![1.0, 2.0, 2.5, 3.0, 3.5])),
        stopword in prop::option::of("[a-z]{3,5}"),
        allow_prefix in prop::option::of("[a-zA-Z0-9]{1,3}"),
        allow_path in any::<bool>(),
    ) -> Filters {
        Filters { entropy, stopword, allow_prefix, allow_path }
    }
}

fn value(stopword: Option<String>) -> impl Strategy<Value = String> {
    let with_stop = match stopword {
        Some(w) => ("[A-Za-z0-9]{0,4}", "[A-Za-z0-9]{0,4}", any::<u64>())
            .prop_map(move |(a, b, bits)| format!("{a}{}{b}", random_case(&w, bits)))
            .boxed(),
        None => "[A-Za-z0-9_]{4,20}".boxed(),
    };
    prop_oneof![
        3 => "[A-Za-z0-9_]{4,20}".boxed(),
        1 => (prop::sample::select(PLACEHOLDERS.to_vec()), any::<u64>())
            .prop_map(|(p, bits)| random_case(p, bits))
            .boxed(),
        1 => (prop::char::range('a', 'z'), 4usize..20)
            .prop_map(|(c, n)| c.to_string().repeat(n))
            .boxed(),
        1 => with_stop,
    ]
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    // Feature: bellu-scan, Property 26: Secret match filtering
    /// **Validates: Requirements 8.5, 8.6, 8.7**
    ///
    /// A match is discarded iff its entropy is below the threshold, it is a
    /// placeholder (any case), it is one repeated character, or a path,
    /// stopword (substring, any case) or regex allowlist entry applies.
    #[test]
    fn secret_match_filtering(
        (f, v) in filters().prop_flat_map(|f| {
            let v = value(f.stopword.clone());
            (Just(f), v)
        }),
        in_fixtures in any::<bool>(),
    ) {
        let mut extra = String::new();
        if let Some(e) = f.entropy {
            extra.push_str(&format!("entropy: {e}\n"));
        }
        if f.stopword.is_some() || f.allow_prefix.is_some() || f.allow_path {
            extra.push_str("allowlist:\n");
            if let Some(w) = &f.stopword {
                extra.push_str(&format!("  stopwords: [{w}]\n"));
            }
            if let Some(p) = &f.allow_prefix {
                extra.push_str(&format!("  regexes: ['^{p}']\n"));
            }
            if f.allow_path {
                extra.push_str("  paths: ['**/fixtures/**']\n");
            }
        }
        let t = TempRules::new(&[(
            "t.yml".into(),
            rule("secrets.t.tok", &extra, "tk_([A-Za-z0-9_]{4,20})", "tk_"),
        )]);
        let ctx = context(t.pack());
        let path = if in_fixtures { "src/fixtures/a.txt" } else { "src/a.txt" };
        let sink = scan(&ctx, &file(path, &format!("v = tk_{v}\n")));

        let low = v.to_lowercase();
        let mut chars = v.chars();
        let first = chars.next();
        let repeated = v.chars().count() > 1 && first.is_some_and(|c| chars.all(|x| x == c));
        let discard = PLACEHOLDERS.contains(&low.as_str())
            || repeated
            || f.entropy.is_some_and(|e| entropy(&v) < e)
            || f.stopword.as_ref().is_some_and(|w| low.contains(w.as_str()))
            || f.allow_prefix.as_ref().is_some_and(|p| v.starts_with(p.as_str()))
            || (f.allow_path && in_fixtures);
        let got = found(&sink, "secrets.t.tok").len();
        prop_assert_eq!(got, usize::from(!discard), "value {:?} filters {:?}", v, f);
    }
}

// ------------------------------------------------------------ Property 27

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    // Feature: bellu-scan, Property 27: Overlapping secret rules
    /// **Validates: Requirements 8.10**
    ///
    /// Two (non-generic) rules matching the same value at the same place give
    /// one Finding: the longer match wins, equal lengths go to the lower ID.
    #[test]
    fn overlapping_secret_rules(
        (a, b) in ("[a-z]{1,6}", "[a-z]{1,6}").prop_filter("distinct ids", |(a, b)| a != b),
        (prefix_a, prefix_b) in (any::<bool>(), any::<bool>()),
        letters in "[a-z]{8,16}",
        filler in 0usize..4,
    ) {
        let regex = |prefix: bool| {
            if prefix { "v = (tk_[a-z]{8,16})" } else { "(tk_[a-z]{8,16})" }
        };
        let (id_a, id_b) = (format!("secrets.t.{a}"), format!("secrets.t.{b}"));
        let t = TempRules::new(&[
            ("a.yml".into(), rule(&id_a, "", regex(prefix_a), "tk_")),
            ("b.yml".into(), rule(&id_b, "", regex(prefix_b), "tk_")),
        ]);
        let ctx = context(t.pack());
        let text = format!("{}v = tk_{letters}\n", "other\n".repeat(filler));
        let got = found(&scan(&ctx, &file("a.txt", &text)), "secrets.t.");
        let winner = if prefix_a != prefix_b {
            if prefix_a { &id_a } else { &id_b }
        } else {
            std::cmp::min(&id_a, &id_b)
        };
        let line = u32::try_from(filler + 1).unwrap();
        prop_assert_eq!(got, vec![(winner.clone(), line)]);
    }
}

// ------------------------------------------------------------ Property 28

fn builtin() -> &'static RulePack {
    static P: OnceLock<RulePack> = OnceLock::new();
    P.get_or_init(|| RulePack::builtin().unwrap())
}

proptest! {
    // Each case prepares the Engine with the whole built-in pack (slow in
    // debug builds), so fewer cases.
    #![proptest_config(ProptestConfig::with_cases(16))]

    // Feature: bellu-scan, Property 28: Private key span
    /// **Validates: Requirements 8.3**
    ///
    /// A key block of `n` lines (header, body, footer) starting at line `s`
    /// gives one Finding with `start_line = s` and `end_line = s + n - 1`.
    #[test]
    fn private_key_span(
        label in prop::sample::select(vec!["RSA ", "EC ", "DSA ", "OPENSSH ", "ENCRYPTED ", ""]),
        body in prop::collection::vec("[A-Za-z0-9+/]{64}", 1..12),
        before in 0usize..8,
        after in 0usize..3,
    ) {
        let mut text = String::new();
        for i in 0..before {
            text.push_str(&format!("note {i}\n"));
        }
        text.push_str(&format!("-----BEGIN {label}PRIVATE KEY-----\n"));
        for l in &body {
            text.push_str(l);
            text.push('\n');
        }
        text.push_str(&format!("-----END {label}PRIVATE KEY-----\n"));
        for i in 0..after {
            text.push_str(&format!("tail {i}\n"));
        }
        // `context` takes the pack by value; the built-in pack is cloned.
        let ctx = context(builtin().clone());
        let sink = scan(&ctx, &file("notes.txt", &text));
        let keys: Vec<_> = sink
            .findings
            .iter()
            .filter(|f| f.finding.rule_id() == "secrets.generic.private-key")
            .map(|f| (f.finding.start_line(), f.finding.end_line()))
            .collect();
        let s = u32::try_from(before + 1).unwrap();
        let n = u32::try_from(body.len() + 2).unwrap();
        prop_assert_eq!(keys, vec![(s, s + n - 1)]);
    }
}

// ------------------------------------------------------------ Property 47

fn luhn_check_digit(digits: &[u8]) -> u8 {
    // Digits counted from the right, with the check digit to come at
    // position 0: double every digit at an odd position.
    let sum: u32 = digits
        .iter()
        .rev()
        .enumerate()
        .map(|(i, &d)| {
            let d = u32::from(d);
            if i % 2 == 0 {
                let x = d * 2;
                if x > 9 { x - 9 } else { x }
            } else {
                d
            }
        })
        .sum();
    u8::try_from((10 - sum % 10) % 10).unwrap()
}

fn card() -> impl Strategy<Value = String> {
    (prop::collection::vec(0u8..10, 14), any::<bool>()).prop_map(|(rest, spaced)| {
        let mut d = vec![4u8];
        d.extend(rest);
        d.push(luhn_check_digit(&d));
        let s: String = d.iter().map(|x| char::from(b'0' + x)).collect();
        if spaced {
            s.as_bytes()
                .chunks(4)
                .map(|c| std::str::from_utf8(c).unwrap())
                .collect::<Vec<_>>()
                .join(" ")
        } else {
            s
        }
    })
}

fn personal_value() -> impl Strategy<Value = (&'static str, String)> {
    prop_oneof![
        (
            "[a-z]{3,10}",
            "[a-z]{2,8}",
            "[a-z]{2,8}",
            prop::sample::select(vec!["io", "net", "org", "de"])
        )
            .prop_map(|(a, b, d, tld)| ("email", format!("{a}.{b}@corp{d}.{tld}"))),
        card().prop_map(|c| ("card-number", c)),
        (1u32..666, 1u32..100, 1u32..10_000)
            .prop_map(|(a, g, s)| ("national-id", format!("{a:03}-{g:02}-{s:04}"))),
    ]
}

/// A fixed value of each category, for the value-independence check.
fn baseline(category: &str) -> &'static str {
    match category {
        "email" => "jane.doe@corp.io",
        "card-number" => "4111111111111111",
        _ => "123-45-6789",
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    // Feature: bellu-scan, Property 47: Data classification never stores values
    /// **Validates: Requirements 31.1, 31.2, 31.3**
    ///
    /// The Finding names the category and the file and is byte-for-byte the
    /// Finding that a fixed, different value of the same category at the
    /// same place gives. So no substring of the value (of any length) is in
    /// it beyond what the fixed text already holds.
    #[test]
    fn data_classification_never_stores_values((category, v) in personal_value(), line in 1usize..5) {
        let t = TempRules::new(&[(
            "t.yml".into(),
            rule("secrets.t.tok", "", "tk_([a-z]{8})", "tk_"),
        )]);
        let ctx = context(t.pack());
        let layout = |value: &str| format!("{}contact: {value}\n", "x\n".repeat(line - 1));
        let rule_id = format!("secrets.data-classification.{category}");
        let one = |value: &str| {
            let sink = scan(&ctx, &file("data/people.txt", &layout(value)));
            let hits: Vec<_> = sink
                .findings
                .into_iter()
                .filter(|f| f.finding.rule_id().starts_with("secrets.data-classification."))
                .collect();
            hits
        };
        let hits = one(&v);
        prop_assert_eq!(hits.len(), 1, "{:?}", hits.iter().map(|h| h.finding.rule_id()).collect::<Vec<_>>());
        let f = &hits[0].finding;
        prop_assert_eq!(f.rule_id(), rule_id.as_str());
        prop_assert_eq!(f.file().as_str(), "data/people.txt");
        match f.details() {
            Details::DataClassification(d) => prop_assert_eq!(d.category.as_str(), category),
            other => prop_assert!(false, "details {:?}", other),
        }
        let json = serde_json::to_string(f).unwrap();
        let base = one(baseline(category));
        prop_assert_eq!(base.len(), 1);
        let base_json = serde_json::to_string(&base[0].finding).unwrap();
        prop_assert_eq!(&json, &base_json, "the Finding depends on the value");
        prop_assert!(!json.contains(v.as_str()));
    }
}
