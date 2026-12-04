//! Property tests of Framework_Model validation (Property 79, task 21.28).
//! Fixtures are written by the Bellu Code team (Req 43.14).
use std::path::Path;

use bellu_scan_rules::{
    CheckOptions, FrameworkModel, Language, Rule, SastRule, parse_framework, parse_yaml_rule,
};
use proptest::prelude::*;

const SOURCE: &str = "bellu-code-team";
const CWES: &[&str] = &["CWE-79", "CWE-89", "CWE-22", "CWE-78"];

#[derive(Debug, Clone)]
struct Entry {
    cwe: Vec<&'static str>,
    call: String,
    arg: Option<u32>,
}

#[derive(Debug, Clone)]
struct Model {
    name: String,
    langs: Vec<Language>,
    author: Option<String>,
    source: Option<String>,
    sources: Vec<Entry>,
    sinks: Vec<Entry>,
    sanitizers: Vec<Entry>,
    /// Raw extra top-level lines.
    extra: String,
}

impl Model {
    fn entries(label: &str, list: &[Entry]) -> String {
        if list.is_empty() {
            return String::new();
        }
        let mut s = format!("{label}:\n");
        for e in list {
            s.push_str("  - ");
            if !e.cwe.is_empty() {
                s.push_str(&format!("cwe: [{}]\n    ", e.cwe.join(", ")));
            }
            s.push_str(&format!("match: {{\"call\": \"{}\"", e.call));
            if let Some(a) = e.arg {
                s.push_str(&format!(", \"arg\": {a}"));
            }
            s.push_str("}\n");
        }
        s
    }

    fn text(&self) -> String {
        let langs: Vec<&str> = self.langs.iter().map(|l| l.as_str()).collect();
        let mut s = String::new();
        if !self.name.is_empty() {
            s.push_str(&format!("framework: {}\n", self.name));
        }
        s.push_str(&format!("languages: [{}]\n", langs.join(", ")));
        if let Some(a) = &self.author {
            s.push_str(&format!("author: \"{a}\"\n"));
        }
        if let Some(a) = &self.source {
            s.push_str(&format!("source: \"{a}\"\n"));
        }
        s.push_str(&Self::entries("sources", &self.sources));
        s.push_str(&Self::entries("sinks", &self.sinks));
        s.push_str(&Self::entries("sanitizers", &self.sanitizers));
        s.push_str(&self.extra);
        s
    }
}

fn languages() -> impl Strategy<Value = Vec<Language>> {
    let all: Vec<Language> = Language::ALL
        .into_iter()
        .filter(|l| *l != Language::Generic)
        .collect();
    prop::sample::subsequence(all, 1..=4)
}

fn cwes(min: usize) -> impl Strategy<Value = Vec<&'static str>> {
    prop::sample::subsequence(CWES.to_vec(), min..=3)
}

fn entry(cwe_min: usize, arg: bool) -> impl Strategy<Value = Entry> {
    (
        cwes(cwe_min),
        "[a-z]{1,5}(\\.[a-z]{1,5}){0,2}",
        prop::option::of(0u32..3),
    )
        .prop_map(move |(cwe, call, a)| Entry {
            cwe,
            call,
            arg: if arg { a } else { None },
        })
}

fn valid_model() -> impl Strategy<Value = Model> {
    (
        "[a-z][a-z0-9_-]{0,31}",
        languages(),
        prop::collection::vec(entry(0, false), 0..3),
        prop::collection::vec(entry(1, true), 0..3),
        prop::collection::vec(entry(0, false), 0..3),
        "[a-z]{1,8}",
    )
        .prop_filter("a model needs an entry", |(_, _, a, b, c, _)| {
            a.len() + b.len() + c.len() > 0
        })
        .prop_map(|(name, langs, sources, sinks, sanitizers, author)| Model {
            name,
            langs,
            author: Some(author),
            source: Some(SOURCE.to_owned()),
            sources,
            sinks,
            sanitizers,
            extra: String::new(),
        })
}

/// A defect and the key the error must name.
#[derive(Debug, Clone)]
enum Defect {
    NoFramework,
    BadName(String),
    NoAuthor,
    BlankAuthor,
    NoSource,
    WrongSource(String),
    SinkWithoutCwe,
    NoEntries,
    UnknownKey(String),
    UnknownLanguage,
    NoLanguages,
    BadMatch,
}

fn defect() -> impl Strategy<Value = Defect> {
    prop_oneof![
        Just(Defect::NoFramework),
        prop_oneof![
            "[A-Z][a-z]{0,5}",
            "[0-9][a-z]{0,5}",
            "[a-z]{1,4} [a-z]{1,4}",
            "[a-z]{33,40}",
        ]
        .prop_map(Defect::BadName),
        Just(Defect::NoAuthor),
        Just(Defect::BlankAuthor),
        Just(Defect::NoSource),
        "[a-z]{1,8}"
            .prop_filter("not the source", |s| s != SOURCE)
            .prop_map(Defect::WrongSource),
        Just(Defect::SinkWithoutCwe),
        Just(Defect::NoEntries),
        "x_[a-z]{1,8}".prop_map(Defect::UnknownKey),
        Just(Defect::UnknownLanguage),
        Just(Defect::NoLanguages),
        Just(Defect::BadMatch),
    ]
}

/// The text with the defect, and the key its error names.
fn break_model(mut m: Model, d: &Defect) -> (String, String) {
    let key = match d {
        Defect::NoFramework => {
            m.name.clear();
            "framework".to_owned()
        }
        Defect::BadName(n) => {
            m.name = format!("\"{n}\"");
            "framework".to_owned()
        }
        Defect::NoAuthor => {
            m.author = None;
            "author".to_owned()
        }
        Defect::BlankAuthor => {
            m.author = Some("  ".to_owned());
            "author".to_owned()
        }
        Defect::NoSource => {
            m.source = None;
            "source".to_owned()
        }
        Defect::WrongSource(s) => {
            m.source = Some(s.clone());
            "source".to_owned()
        }
        Defect::SinkWithoutCwe => {
            m.sinks.push(Entry {
                cwe: Vec::new(),
                call: "bad.sink".to_owned(),
                arg: None,
            });
            "sinks".to_owned()
        }
        Defect::NoEntries => {
            m.sources.clear();
            m.sinks.clear();
            m.sanitizers.clear();
            "sources".to_owned()
        }
        Defect::UnknownKey(k) => {
            m.extra = format!("{k}: 1\n");
            k.clone()
        }
        Defect::UnknownLanguage => {
            let t = m.text().replacen("languages: [", "languages: [cobol, ", 1);
            return (t, "languages[0]".to_owned());
        }
        Defect::NoLanguages => {
            m.langs.clear();
            "languages".to_owned()
        }
        Defect::BadMatch => {
            m.sources.insert(
                0,
                Entry {
                    cwe: Vec::new(),
                    call: "not a name".to_owned(),
                    arg: None,
                },
            );
            "sources[0].match.call".to_owned()
        }
    };
    (m.text(), key)
}

fn sast_rule(langs: &[Language], cwe: &[&str], frameworks: &str) -> SastRule {
    let langs: Vec<&str> = langs.iter().map(|l| l.as_str()).collect();
    let text = format!(
        "id: code.test.fw\nlanguages: [{}]\nmessage: m\nseverity: high\ncwe: [{}]\nowasp: [A03:2021]\nauthor: t\nsource: bellu-code-team\ntaint:\n  sources: [ {{ call: own_src }} ]\n  sinks: [ {{ call: own_sink, arg: 0 }} ]\n{frameworks}examples:\n  positive: [\"x\"]\n  negative: [\"y\"]\n",
        langs.join(", "),
        cwe.join(", ")
    );
    match parse_yaml_rule(
        &text,
        Path::new("rule.yml"),
        CheckOptions {
            require_examples: false,
        },
    ) {
        Ok(Rule::Sast(r)) => r,
        other => panic!("{other:?}\n{text}"),
    }
}

fn parse(text: &str) -> Result<FrameworkModel, Vec<bellu_scan_rules::RuleError>> {
    parse_framework(text, Path::new("rules/frameworks/m.yml"))
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(256))]

    // Feature: bellu-scan, Property 79: Framework_Model validation
    /// **Validates: Requirements 18.11, 18.12**
    #[test]
    fn prop79_valid_models_parse(m in valid_model()) {
        let text = m.text();
        let got = parse(&text).unwrap_or_else(|e| panic!("{e:?}\n{text}"));
        prop_assert_eq!(&got.framework, &m.name);
        prop_assert_eq!(&got.languages, &m.langs);
        prop_assert_eq!(got.sources.len(), m.sources.len());
        prop_assert_eq!(got.sinks.len(), m.sinks.len());
        prop_assert_eq!(got.sanitizers.len(), m.sanitizers.len());
        for (e, want) in got.sinks.iter().zip(&m.sinks) {
            let have: Vec<&str> = e.cwe.iter().map(|c| c.as_str()).collect();
            prop_assert_eq!(have, want.cwe.clone());
        }
    }

    // Feature: bellu-scan, Property 79: Framework_Model validation
    /// **Validates: Requirements 18.12**
    #[test]
    fn prop79_invalid_models_name_the_path_and_key(m in valid_model(), d in defect()) {
        let (text, key) = break_model(m, &d);
        let path = Path::new("rules/frameworks/m.yml");
        let errs = parse_framework(&text, path)
            .err()
            .unwrap_or_else(|| panic!("{d:?} was accepted:\n{text}"));
        prop_assert!(!errs.is_empty());
        prop_assert!(errs.iter().all(|e| e.path == path));
        prop_assert!(
            errs.iter().any(|e| e.key.as_deref() == Some(key.as_str())),
            "{:?}: no error names `{}`: {:?}",
            d,
            key,
            errs.iter().map(ToString::to_string).collect::<Vec<_>>()
        );
        prop_assert!(errs.iter().all(|e| e.to_string().starts_with("rules/frameworks/m.yml")));
    }

    // Feature: bellu-scan, Property 79: Framework_Model validation
    /// **Validates: Requirements 18.12**
    #[test]
    fn prop79_malformed_yaml_names_the_path(junk in "[\\[{:,]{1,6}") {
        let path = Path::new("rules/frameworks/m.yml");
        if let Err(errs) = parse_framework(&format!("framework: {junk}\n  - x: [\n"), path) {
            prop_assert!(!errs.is_empty() && errs.iter().all(|e| e.path == path));
        }
    }

    // Feature: bellu-scan, Property 79: Framework_Model validation
    /// **Validates: Requirements 18.11**
    #[test]
    fn prop79_serves_and_apply(
        m in valid_model(),
        rule_langs in languages(),
        rule_cwe in cwes(1),
        listed in any::<bool>(),
    ) {
        let model = parse(&m.text()).unwrap();
        let fw = if listed { format!("  frameworks: [{}]\n", m.name) } else { String::new() };
        let base = sast_rule(&rule_langs, &rule_cwe, &fw);

        // `serves`: the model and the rule share a language.
        prop_assert_eq!(
            model.serves(&base),
            rule_langs.iter().any(|l| m.langs.contains(l))
        );

        // `apply` adds the entries whose classes the rule has (or that name
        // none), in order, once each, and keeps the rule's own entries.
        let mut once = base.clone();
        model.apply(&mut once);
        let spec = base.taint.as_ref().unwrap();
        let got = once.taint.as_ref().unwrap();
        let expect = |own: &[bellu_scan_rules::TaintMatcher], entries: &[bellu_scan_rules::ModelEntry]| {
            let mut v = own.to_vec();
            for e in entries {
                if (e.cwe.is_empty() || e.cwe.iter().any(|c| rule_cwe.contains(&c.as_str()))) && !v.contains(&e.matcher) {
                    v.push(e.matcher.clone());
                }
            }
            v
        };
        prop_assert_eq!(&got.sources, &expect(&spec.sources, &model.sources));
        prop_assert_eq!(&got.sinks, &expect(&spec.sinks, &model.sinks));
        prop_assert_eq!(&got.sanitizers, &expect(&spec.sanitizers, &model.sanitizers));
        prop_assert!(got.sinks.starts_with(&spec.sinks));

        // Idempotent: a second `apply` changes nothing.
        let mut twice = once.clone();
        model.apply(&mut twice);
        prop_assert_eq!(&twice, &once);

        // A rule without `taint` is left alone.
        let mut plain = base.clone();
        plain.taint = None;
        let before = plain.clone();
        model.apply(&mut plain);
        prop_assert_eq!(plain, before);
    }
}
