//! Compliance mapping of the built-in Rule_Pack (Req 25.1, 25.6).
use bellu_scan_rules::{Framework, Origin, Rule, RulePack, parse_rego};

fn is_misconfiguration(r: &bellu_scan_rules::LoadedRule) -> bool {
    matches!(r.rule, Rule::Rego(_))
        && r.origin == Origin::Builtin
        && r.meta.engine == bellu_scan_finding::Engine::Iac
}

#[test]
fn at_least_half_of_the_misconfiguration_rules_are_mapped() {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    let rules: Vec<_> = pack
        .rules()
        .iter()
        .filter(|r| is_misconfiguration(r))
        .collect();
    let mapped = rules.iter().filter(|r| !r.meta.tags.is_empty()).count();
    assert!(!rules.is_empty());
    assert!(
        mapped * 2 >= rules.len(),
        "{mapped} of {} rules are mapped",
        rules.len()
    );
}

#[test]
fn every_framework_has_mapped_rules_and_every_tag_is_valid() {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    for f in Framework::ALL {
        let n = pack
            .rules()
            .iter()
            .flat_map(|r| r.meta.tags.iter())
            .filter(|t| Framework::split_tag(t).is_some_and(|(g, _)| g == f))
            .count();
        assert!(n > 0, "no rule maps to {f}");
    }
    for r in pack.rules().iter().filter(|r| is_misconfiguration(r)) {
        for t in &r.meta.tags {
            assert!(Framework::split_tag(t).is_some(), "{}: {t}", r.meta.id);
        }
    }
}

#[test]
fn rego_rule_with_an_unknown_framework_is_rejected() {
    let text = "# METADATA\n# title: T\n# custom:\n#   id: iac.k8s.t\n#   severity: low\n#   description: d.\n#   resolution: r.\n#   author: me\n#   source: bellu-code-team\n#   inputs: [kubernetes]\n#   compliance: [\"HIPAA:164.312\"]\npackage bellu.iac.k8s.t\n";
    let errors = parse_rego(text, std::path::Path::new("t.rego"))
        .expect_err("unknown framework must be rejected");
    let shown: Vec<String> = errors.iter().map(ToString::to_string).collect();
    assert!(
        shown.iter().any(|e| e.contains("HIPAA:164.312")),
        "{shown:?}"
    );
}
