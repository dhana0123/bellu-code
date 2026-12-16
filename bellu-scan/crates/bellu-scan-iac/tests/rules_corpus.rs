//! Every built-in Rego rule compiles, fails on its failing fixtures and is
//! silent on its passing fixtures (Req 23.9, 26.2 to 26.4), and the pack
//! meets the [M] rule counts (Req 23.1, 23.2, 23.4).
use std::time::Duration;

use bellu_scan_iac::{CompiledRule, run_fixture};
use bellu_scan_rules::{Rule, RulePack};

/// `(file name, text)` pairs.
type Files = Vec<(String, String)>;

fn compiled() -> Vec<(CompiledRule, Files, Files)> {
    let pack = RulePack::builtin().expect("builtin pack loads");
    pack.rules()
        .iter()
        .filter_map(|l| {
            let Rule::Rego(r) = &l.rule else { return None };
            let c = CompiledRule::compile(r, &l.path, Duration::from_secs(5))
                .unwrap_or_else(|e| panic!("{e}"));
            let fx = |v: &Vec<bellu_scan_rules::Fixture>| {
                v.iter()
                    .map(|f| (f.path.display().to_string(), f.text.clone()))
                    .collect()
            };
            Some((c, fx(&r.fail_fixtures), fx(&r.pass_fixtures)))
        })
        .collect()
}

#[test]
fn fixtures_behave_for_every_rule() {
    let mut problems = Vec::new();
    for (rule, fails, passes) in compiled() {
        if fails.is_empty() || passes.is_empty() {
            problems.push(format!(
                "{}: needs a failing and a passing fixture",
                rule.id
            ));
        }
        for (name, text) in &fails {
            match run_fixture(&rule, name, text) {
                Ok(0) => problems.push(format!("{}: {name} gave no result", rule.id)),
                Ok(_) => {}
                Err(e) => problems.push(format!("{}: {e}", rule.id)),
            }
        }
        for (name, text) in &passes {
            match run_fixture(&rule, name, text) {
                Ok(0) => {}
                Ok(n) => problems.push(format!("{}: {name} gave {n} result(s)", rule.id)),
                Err(e) => problems.push(format!("{}: {e}", rule.id)),
            }
        }
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn rule_counts_meet_targets() {
    let pack = RulePack::builtin().expect("builtin pack loads");
    let count = |prefix: &str| {
        pack.rules()
            .iter()
            .filter(|l| l.meta.id.starts_with(prefix))
            .count()
    };
    assert!(
        count("iac.docker.") >= 25,
        "docker {}",
        count("iac.docker.")
    );
    assert!(count("iac.k8s.") >= 100, "k8s {}", count("iac.k8s."));
    let cloud = count("iac.aws.") + count("iac.azure.") + count("iac.gcp.");
    assert!(cloud >= 250, "cloud {cloud}");
    assert!(count("iac.cfn.") >= 60, "cfn {}", count("iac.cfn."));
    assert!(count("iac.aws.") > 0 && count("iac.azure.") > 0 && count("iac.gcp.") > 0);
}
