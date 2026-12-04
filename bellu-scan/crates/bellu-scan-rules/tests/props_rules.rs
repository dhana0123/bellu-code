//! Property tests for rule selection, the YAML round trip and rule
//! validation errors (task 6.3; Properties 2, 30, 31). Property 29 (the
//! example harness) lives in `bellu-scan-rule-tests`, which owns the harness.
use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};
use std::sync::OnceLock;
use std::sync::atomic::{AtomicUsize, Ordering};

use bellu_scan_rules::{
    CheckOptions, LoadOptions, Rule, RuleErrorKind, RulePack, Selection, parse_yaml_rule,
};
use proptest::prelude::*;
use proptest::sample::Index;

fn builtin() -> &'static RulePack {
    static P: OnceLock<RulePack> = OnceLock::new();
    P.get_or_init(|| RulePack::builtin().unwrap_or_else(|e| panic!("{e}")))
}

/// A temporary folder removed on drop.
struct TempDir(PathBuf);

impl TempDir {
    fn new() -> Self {
        static N: AtomicUsize = AtomicUsize::new(0);
        let p = std::env::temp_dir().join(format!(
            "bellu-scan-rules-props-{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        TempDir(p)
    }

    fn write(&self, rel: &str, text: &str) -> PathBuf {
        let p = self.0.join(rel);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(&p, text).unwrap();
        p
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

// ------------------------------------------------------------ Property 2

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 2: Rule selection
    /// **Validates: Requirements 1.11, 1.12, 1.13, 1.14**
    ///
    /// For known IDs, the rules that run are `(R or all) \ X`. Any ID that
    /// is not loaded, in either list, makes selection fail and names it
    /// (the CLI maps this to exit code 2, see `unknown_rule_id_exits_2`).
    #[test]
    fn rule_selection(
        r in prop::collection::vec(any::<Index>(), 0..6),
        x in prop::collection::vec(any::<Index>(), 0..6),
        unknown in prop::option::of(("[a-z]{3,8}", any::<bool>())),
    ) {
        let pack = builtin();
        let ids: Vec<&str> = pack.rules().iter().map(|l| l.meta.id.as_str()).collect();
        let enable: Vec<String> = r.iter().map(|i| (*i.get(&ids)).to_owned()).collect();
        let disable: Vec<String> = x.iter().map(|i| (*i.get(&ids)).to_owned()).collect();
        let mut sel = Selection {
            enable: enable.clone(),
            disable: disable.clone(),
            ..Selection::default()
        };
        if let Some((name, in_enable)) = &unknown {
            let bad = format!("secrets.no-such.{name}");
            if *in_enable {
                sel.enable.push(bad);
            } else {
                sel.disable.push(bad);
            }
        }
        match pack.select(&sel) {
            Ok(got) => {
                prop_assert!(unknown.is_none(), "unknown ID accepted");
                let got: BTreeSet<&str> = got.iter().map(|l| l.meta.id.as_str()).collect();
                let base: BTreeSet<&str> = if enable.is_empty() {
                    ids.iter().copied().collect()
                } else {
                    enable.iter().map(String::as_str).collect()
                };
                let off: BTreeSet<&str> = disable.iter().map(String::as_str).collect();
                let want: BTreeSet<&str> = base.difference(&off).copied().collect();
                prop_assert_eq!(got, want);
            }
            Err(e) => {
                let (name, _) = unknown.as_ref().expect("selection of known IDs failed");
                prop_assert_eq!(e.unknown, vec![format!("secrets.no-such.{name}")]);
            }
        }
    }
}

// ------------------------------------------------------------ Property 30

/// Single-quoted YAML scalar.
fn q(s: &str) -> String {
    format!("'{}'", s.replace('\'', "''"))
}

fn list(items: &[String]) -> String {
    let quoted: Vec<String> = items.iter().map(|s| q(s)).collect();
    format!("[{}]", quoted.join(", "))
}

const SEVERITIES: [&str; 5] = ["critical", "high", "medium", "low", "info"];

prop_compose! {
    fn secrets_rule_text()(
        seg in ("[a-z][a-z0-9-]{0,8}", "[a-z][a-z0-9_]{0,8}"),
        title in "[A-Za-z][A-Za-z0-9 ,.'-]{0,30}",
        description in prop::option::of("[A-Za-z][A-Za-z0-9 .']{0,40}"),
        severity in prop::sample::select(SEVERITIES.to_vec()),
        keywords in prop::collection::btree_set("[a-z][a-z_]{1,6}", 1..4),
        width in 8u32..24,
        group in any::<bool>(),
        entropy in prop::option::of(0u32..32),
        tags in prop::sample::subsequence(vec!["CWE-798", "CWE-321", "api", "token"], 0..3),
        resolution in prop::option::of("[A-Za-z][A-Za-z0-9 .]{0,30}"),
        paths in prop::sample::subsequence(vec!["**/fixtures/**", "test/*.txt", "docs/**"], 0..3),
        stopwords in prop::collection::btree_set("[a-z]{3,6}", 0..3),
        allow_regex in prop::option::of("[a-z]{2,5}"),
        negative in prop::collection::btree_set("[A-Z][A-Z ]{0,11}", 1..3),
    ) -> String {
        let keywords: Vec<String> = keywords.into_iter().collect();
        let stopwords: Vec<String> = stopwords.into_iter().collect();
        let negative: Vec<String> = negative.into_iter().collect();
        let kw = &keywords[0];
        let mut t = format!(
            "id: secrets.{}.{}\ntitle: {}\nseverity: {severity}\nauthor: tester\n\
             source: bellu-code-team\nkeywords: {}\nregex: {}\n",
            seg.0, seg.1, q(&title), list(&keywords),
            q(&format!("({kw}[a-z0-9]{{{width}}})")),
        );
        if let Some(d) = &description {
            t.push_str(&format!("description: {}\n", q(d)));
        }
        if group {
            t.push_str("secret_group: 1\n");
        }
        if let Some(e) = entropy {
            t.push_str(&format!("entropy: {}\n", f64::from(e) / 4.0));
        }
        if !tags.is_empty() {
            let tags: Vec<String> = tags.iter().map(|s| (*s).to_owned()).collect();
            t.push_str(&format!("tags: {}\n", list(&tags)));
        }
        if let Some(r) = &resolution {
            t.push_str(&format!("resolution: {}\n", q(r)));
        }
        if !paths.is_empty() || !stopwords.is_empty() || allow_regex.is_some() {
            t.push_str("allowlist:\n");
            if !paths.is_empty() {
                let p: Vec<String> = paths.iter().map(|s| (*s).to_owned()).collect();
                t.push_str(&format!("  paths: {}\n", list(&p)));
            }
            if !stopwords.is_empty() {
                t.push_str(&format!("  stopwords: {}\n", list(&stopwords)));
            }
            if let Some(r) = &allow_regex {
                t.push_str(&format!("  regexes: {}\n", list(&[format!("^{r}")])));
            }
        }
        let positive = format!("k = {kw}{}", "a1".repeat(width as usize).chars().take(width as usize).collect::<String>());
        t.push_str(&format!("examples:\n  positive: {}\n", list(&[positive])));
        t.push_str(&format!("  negative: {}\n", list(&negative)));
        t
    }
}

prop_compose! {
    fn sast_rule_text()(
        lang in prop::sample::select(vec!["python", "javascript"]),
        name in "[a-z][a-z0-9-]{0,10}",
        callee in "[a-z][a-z_]{0,10}",
        severity in prop::sample::select(SEVERITIES.to_vec()),
        cwe in prop::sample::subsequence(vec!["CWE-95", "CWE-78", "CWE-89"], 1..3),
        exclude_literal in any::<bool>(),
    ) -> String {
        let not = if exclude_literal {
            format!("    - not: {{ call: {{ callee: {callee}, args: {{ positional: [ {{ literal: string }} ] }} }} }}\n")
        } else {
            String::new()
        };
        let cwe: Vec<String> = cwe.iter().map(|s| (*s).to_owned()).collect();
        format!(
            "id: code.{lang}.{name}\nlanguages: [{lang}]\nmessage: {callee} called with $ARG\n\
             severity: {severity}\ncwe: {}\nauthor: tester\nsource: bellu-code-team\n\
             pattern:\n  all:\n    - call: {{ callee: {callee}, args: {{ positional: [ $ARG ] }} }}\n{not}\
             examples:\n  positive: [{}]\n  negative: [{}]\n",
            list(&cwe),
            q(&format!("{callee}(x)")),
            q(&format!("{callee}_other(x)")),
        )
    }
}

fn parse(text: &str) -> Rule {
    parse_yaml_rule(text, Path::new("r.yml"), CheckOptions::default())
        .unwrap_or_else(|e| panic!("{e:?}\n{text}"))
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 30: Rule YAML round trip
    /// **Validates: Requirements 8.8, 17.4, 17.5, 17.12, 18.2**
    #[test]
    fn rule_yaml_round_trip(text in prop_oneof![secrets_rule_text(), sast_rule_text()]) {
        let r = parse(&text);
        let yaml = r.to_canonical_yaml().expect("YAML rules serialize");
        let back = parse(&yaml);
        prop_assert_eq!(&back, &r, "{}", yaml);
        prop_assert_eq!(back.to_canonical_yaml().unwrap(), yaml);
    }
}

// ------------------------------------------------------------ Property 31

const VALID: &str = "\
id: secrets.prop.ID
title: Test token
severity: high
author: tester
source: bellu-code-team
keywords: [tst_]
regex: '(tst_[a-z0-9]{12})'
secret_group: 1
examples:
  positive: ['k = tst_a8f3k2m9q1z7']
  negative: ['k = tst_short']
";

const PATTERN: &str = "\
id: code.python.ID
languages: [python]
message: eval called with $ARG
severity: medium
author: tester
source: bellu-code-team
pattern:
  call: { callee: eval, args: { positional: [ $ARG ] } }
examples:
  positive: ['eval(x)']
  negative: ['print(x)']
";

#[derive(Debug, Clone, Copy)]
enum Bad {
    Yaml,
    Regex,
    Language,
    NoAuthor,
    NoSource,
    DuplicateId,
    RegoNoMetadata,
}

fn bad() -> impl Strategy<Value = Bad> {
    prop::sample::select(vec![
        Bad::Yaml,
        Bad::Regex,
        Bad::Language,
        Bad::NoAuthor,
        Bad::NoSource,
        Bad::DuplicateId,
        Bad::RegoNoMetadata,
    ])
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(96))]

    // Feature: bellu-scan, Property 31: Rule validation errors
    /// **Validates: Requirements 8.9, 10.3, 10.8, 17.9, 17.10, 23.9, 26.5, 37.5**
    ///
    /// Loading fails (no Engine can run) and some error names the rule ID or
    /// the file, with a message. The CLI exit code 2 for this case is
    /// checked in `bellu-scan-cli` (`invalid_rule_dir_exits_2_naming_rule_or_file`).
    /// Rego compile errors are reported by the IaC_Engine and are not
    /// covered here.
    #[test]
    fn rule_validation_errors(
        kind in bad(),
        id in "[a-z][a-z0-9-]{0,10}",
        file in "[a-z][a-z0-9_]{0,10}",
        good_rules in 0usize..3,
    ) {
        let dir = TempDir::new();
        for i in 0..good_rules {
            dir.write(&format!("ok/{i}.yml"), &VALID.replace("ID", &format!("ok{i}")));
        }
        let secret = VALID.replace("ID", &id);
        let (text, rel) = match kind {
            Bad::Yaml => (secret.replace("keywords: [tst_]", "keywords: [tst_"), format!("{file}.yml")),
            Bad::Regex => (secret.replace("[a-z0-9]{12})", "[a-z0-9{12})"), format!("{file}.yml")),
            Bad::Language => (
                PATTERN.replace("ID", &id).replace("[python]", "[python, cobol]"),
                format!("{file}.yaml"),
            ),
            Bad::NoAuthor => (secret.replace("author: tester\n", ""), format!("{file}.yml")),
            Bad::NoSource => (secret.replace("source: bellu-code-team\n", ""), format!("{file}.yml")),
            Bad::DuplicateId => {
                dir.write(&format!("first/{file}.yml"), &secret);
                (secret.clone(), format!("second/{file}.yml"))
            }
            Bad::RegoNoMetadata => (
                format!("package x.{}\n\ndeny contains 1 if {{ true }}\n", id.replace('-', "_")),
                format!("{file}.rego"),
            ),
        };
        let path = dir.write(&rel, &text);
        let errs = RulePack::load(&LoadOptions {
            skip_builtin: true,
            user_dir: Some(dir.0.clone()),
            ..LoadOptions::default()
        })
        .expect_err("an invalid rule file must fail the load");
        prop_assert!(!errs.is_empty());
        let rule_id = if matches!(kind, Bad::Language) {
            format!("code.python.{id}")
        } else {
            format!("secrets.prop.{id}")
        };
        let named = errs.iter().any(|e| {
            !e.message.is_empty()
                && (e.path == path || e.rule_id.as_deref() == Some(rule_id.as_str()))
        });
        prop_assert!(named, "{errs}");
        let shown = errs.to_string();
        prop_assert!(
            shown.contains(&rule_id) || shown.contains(&path.display().to_string()),
            "{shown}"
        );
        let expected = match kind {
            Bad::Yaml => RuleErrorKind::InvalidYaml,
            Bad::Regex => RuleErrorKind::InvalidRegex,
            Bad::Language => RuleErrorKind::UnsupportedLanguage,
            Bad::NoAuthor | Bad::NoSource => RuleErrorKind::MissingProvenance,
            Bad::DuplicateId => RuleErrorKind::DuplicateId,
            Bad::RegoNoMetadata => RuleErrorKind::MissingMetadata,
        };
        prop_assert!(errs.iter().any(|e| e.kind == expected), "{errs}");
    }
}
