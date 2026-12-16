//! `bellu-scan meta cli|rules|schema`: JSON for the documentation build
//! (Req 41.2, 41.7).
use bellu_scan_rules::{RulePack, rule_pack_version};
use clap::{Arg, Command};
use serde_json::{Value, json};

fn arg_json(a: &Arg) -> Value {
    let values: Vec<String> = a
        .get_possible_values()
        .iter()
        .map(|v| v.get_name().to_owned())
        .collect();
    let defaults: Vec<String> = a
        .get_default_values()
        .iter()
        .map(|v| v.to_string_lossy().into_owned())
        .collect();
    json!({
        "id": a.get_id().as_str(),
        "long": a.get_long(),
        "short": a.get_short().map(String::from),
        "positional": a.is_positional(),
        "required": a.is_required_set(),
        "takes_value": a.get_action().takes_values(),
        "value_names": a.get_value_names().map(|v| v.iter().map(|n| n.to_string()).collect::<Vec<_>>()),
        "possible_values": values,
        "default": defaults,
        "help": a.get_help().map(ToString::to_string),
    })
}

/// The definition of `cmd` and its subcommands.
pub fn command_json(cmd: &Command) -> Value {
    let args: Vec<Value> = cmd
        .get_arguments()
        .filter(|a| a.get_id() != "help")
        .map(arg_json)
        .collect();
    let subs: Vec<Value> = cmd
        .get_subcommands()
        .filter(|c| c.get_name() != "help")
        .map(command_json)
        .collect();
    json!({
        "name": cmd.get_name(),
        "about": cmd.get_about().map(ToString::to_string),
        "arguments": args,
        "subcommands": subs,
    })
}

/// Metadata of every rule of `pack`, sorted by ID.
pub fn rules_json(pack: &RulePack) -> Value {
    let rules: Vec<Value> = pack
        .rules()
        .iter()
        .map(|r| {
            let m = &r.meta;
            json!({
                "id": m.id,
                "title": m.title,
                "description": m.message,
                "severity": m.severity.as_str(),
                "engine": m.engine.as_str(),
                "kind": m.kind,
                "cwe": m.cwe,
                "owasp": m.owasp,
                "tags": m.tags,
                "languages": m.languages.iter().map(|l| l.as_str()).collect::<Vec<_>>(),
                "resolution": m.resolution,
                // A code rule with a `fix` or `fix_regex`: its findings carry a suggested edit.
                "autofix": matches!(&r.rule, bellu_scan_rules::Rule::Sast(s) if s.fix.is_some() || s.fix_regex.is_some()),
                "source": m.source,
                "author": m.author,
                "path": r.path.to_string_lossy().replace('\\', "/"),
            })
        })
        .collect();
    json!({ "rule_pack_version": rule_pack_version(), "rules": rules })
}
