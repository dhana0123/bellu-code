//! Dockerfile loader: own line parser (continuations, heredocs, `ARG`
//! substitution in `FROM`), emitted as stages of commands.
//!
//! Shape of the value:
//! `{ "preamble": [cmd], "stages": [ { "name", "from", "from_raw", "platform",
//!   "start", "end", "commands": [cmd] } ] }` where
//! `cmd = { "cmd", "flags": [..], "value": [..], "json_form", "original",
//!   "start", "end" }`. `FROM` is not repeated inside `commands`.

use std::collections::HashMap;

use serde_json::{Map, Value, json};

use crate::span::{Span, SpanIndex, push_token};

struct Instr {
    cmd: String,
    rest: String,
    original: String,
    start: usize,
    end: usize,
}

/// Split the file into logical instructions.
fn logical_lines(text: &str) -> Vec<Instr> {
    let lines: Vec<&str> = text.lines().collect();
    let mut escape = '\\';
    // Parser directives: leading `# key=value` comments.
    for l in &lines {
        let t = l.trim();
        if let Some(d) = t.strip_prefix('#') {
            if let Some((k, v)) = d.split_once('=')
                && k.trim().eq_ignore_ascii_case("escape")
                && let Some(c) = v.trim().chars().next()
            {
                escape = c;
            }
        } else {
            break;
        }
    }
    let mut out = Vec::new();
    let mut i = 0;
    while i < lines.len() {
        let first = lines[i];
        let t = first.trim();
        if t.is_empty() || t.starts_with('#') {
            i += 1;
            continue;
        }
        let start = i + 1;
        let mut original = String::from(first);
        let mut joined = String::new();
        let mut cur = first;
        loop {
            let trimmed = cur.trim_end();
            if trimmed.ends_with(escape) {
                joined.push_str(trimmed[..trimmed.len() - escape.len_utf8()].trim_start());
                i += 1;
                // Comment and blank lines inside a continuation are skipped.
                while i < lines.len() && {
                    let n = lines[i].trim();
                    n.is_empty() || n.starts_with('#')
                } {
                    original.push('\n');
                    original.push_str(lines[i]);
                    i += 1;
                }
                if i >= lines.len() {
                    break;
                }
                cur = lines[i];
                original.push('\n');
                original.push_str(cur);
            } else {
                joined.push_str(cur.trim());
                i += 1;
                break;
            }
        }
        let (cmd, rest) = match joined.split_once(char::is_whitespace) {
            Some((c, r)) => (c.to_owned(), r.trim().to_owned()),
            None => (joined.clone(), String::new()),
        };
        let cmd = cmd.to_ascii_uppercase();
        // Heredoc bodies belong to the instruction (RUN, COPY, ADD).
        let mut end = i;
        if matches!(cmd.as_str(), "RUN" | "COPY" | "ADD") {
            for tag in heredoc_tags(&rest) {
                while i < lines.len() {
                    let l = lines[i];
                    original.push('\n');
                    original.push_str(l);
                    i += 1;
                    end = i;
                    if l.trim() == tag {
                        break;
                    }
                }
            }
        }
        out.push(Instr {
            cmd,
            rest,
            original,
            start,
            end: end.max(start),
        });
    }
    out
}

/// Heredoc terminators named on an instruction line (`<<EOF`, `<<-'EOF'`).
fn heredoc_tags(rest: &str) -> Vec<String> {
    let mut tags = Vec::new();
    let b: Vec<char> = rest.chars().collect();
    let mut i = 0;
    while i + 2 < b.len() {
        if b[i] == '<' && b[i + 1] == '<' && (i == 0 || b[i - 1] != '<') {
            let mut j = i + 2;
            if j < b.len() && b[j] == '-' {
                j += 1;
            }
            let mut tag = String::new();
            while j < b.len() && !b[j].is_whitespace() {
                if !matches!(b[j], '\'' | '"') {
                    tag.push(b[j]);
                }
                j += 1;
            }
            if !tag.is_empty() && tag.chars().all(|c| c.is_alphanumeric() || c == '_') {
                tags.push(tag);
            }
            i = j;
        } else {
            i += 1;
        }
    }
    tags
}

/// Leading `--name[=value]` flags, then the remainder.
fn split_flags(rest: &str) -> (Vec<String>, &str) {
    let mut flags = Vec::new();
    let mut s = rest;
    while s.starts_with("--") {
        let end = s.find(char::is_whitespace).unwrap_or(s.len());
        flags.push(s[..end].to_owned());
        s = s[end..].trim_start();
    }
    (flags, s)
}

/// Shell-like word split honouring quotes (quotes are kept out of words).
fn words(s: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut cur = String::new();
    let mut has = false;
    let mut q: Option<char> = None;
    for c in s.chars() {
        match q {
            Some(qc) if c == qc => q = None,
            Some(_) => cur.push(c),
            None if c == '"' || c == '\'' => {
                q = Some(c);
                has = true;
            }
            None if c.is_whitespace() => {
                if has || !cur.is_empty() {
                    out.push(std::mem::take(&mut cur));
                    has = false;
                }
            }
            None => cur.push(c),
        }
    }
    if has || !cur.is_empty() {
        out.push(cur);
    }
    out
}

fn json_form(s: &str) -> Option<Vec<String>> {
    if !s.starts_with('[') {
        return None;
    }
    match serde_json::from_str::<Value>(s) {
        Ok(Value::Array(a)) if a.iter().all(Value::is_string) => Some(
            a.into_iter()
                .filter_map(|v| v.as_str().map(str::to_owned))
                .collect(),
        ),
        _ => None,
    }
}

fn command(i: &Instr) -> Value {
    let (flags, body) = split_flags(&i.rest);
    let (value, is_json) = if let Some(v) = json_form(body) {
        (v, true)
    } else {
        let v = match i.cmd.as_str() {
            // Shell-form commands keep the text verbatim.
            "RUN" | "CMD" | "ENTRYPOINT" | "SHELL" | "ONBUILD" | "LABEL" => {
                if body.is_empty() {
                    vec![]
                } else {
                    vec![body.to_owned()]
                }
            }
            "HEALTHCHECK" => match body.split_once(char::is_whitespace) {
                Some((a, r)) => vec![a.to_owned(), r.trim().to_owned()],
                None if body.is_empty() => vec![],
                None => vec![body.to_owned()],
            },
            _ => words(body),
        };
        (v, false)
    };
    json!({
        "cmd": i.cmd,
        "flags": flags,
        "value": value,
        "json_form": is_json,
        "original": i.original,
        "start": i.start,
        "end": i.end,
    })
}

/// `$X`, `${X}`, `${X:-d}`, `${X-d}`, `${X:+a}`. Unknown names stay literal.
fn substitute(s: &str, vars: &HashMap<String, String>) -> String {
    let b: Vec<char> = s.chars().collect();
    let mut out = String::new();
    let mut i = 0;
    while i < b.len() {
        if b[i] == '$' && i + 1 < b.len() {
            if b[i + 1] == '{' {
                if let Some(close) = b[i + 2..].iter().position(|&c| c == '}') {
                    let inner: String = b[i + 2..i + 2 + close].iter().collect();
                    let (name, op) = match inner.find([':', '-', '+']) {
                        Some(p) => (&inner[..p], Some(&inner[p..])),
                        None => (inner.as_str(), None),
                    };
                    let val = vars.get(name).filter(|v| !v.is_empty());
                    let r = match (op, val) {
                        (None, Some(v)) => Some(v.clone()),
                        (Some(o), _) if o.starts_with(":-") => {
                            Some(val.cloned().unwrap_or_else(|| o[2..].to_owned()))
                        }
                        (Some(o), _) if o.starts_with('-') => {
                            Some(vars.get(name).cloned().unwrap_or_else(|| o[1..].to_owned()))
                        }
                        (Some(o), _) if o.starts_with(":+") => Some(if val.is_some() {
                            o[2..].to_owned()
                        } else {
                            String::new()
                        }),
                        (None, None) => vars.get(name).cloned(),
                        _ => None,
                    };
                    match r {
                        Some(r) => out.push_str(&r),
                        None => out.extend(&b[i..i + 3 + close]),
                    }
                    i += 3 + close;
                    continue;
                }
            } else if b[i + 1].is_alphabetic() || b[i + 1] == '_' {
                let mut j = i + 1;
                while j < b.len() && (b[j].is_alphanumeric() || b[j] == '_') {
                    j += 1;
                }
                let name: String = b[i + 1..j].iter().collect();
                match vars.get(&name) {
                    Some(v) => out.push_str(v),
                    None => out.extend(&b[i..j]),
                }
                i = j;
                continue;
            }
        }
        out.push(b[i]);
        i += 1;
    }
    out
}

/// Load a Dockerfile. Never fails: unknown instructions and flags are kept.
#[must_use]
pub fn load_dockerfile(text: &str) -> (Value, SpanIndex) {
    let instrs = logical_lines(text);
    let mut spans = SpanIndex::new();
    let mut global_args: HashMap<String, String> = HashMap::new();
    let mut preamble: Vec<Value> = Vec::new();
    let mut stages: Vec<Map<String, Value>> = Vec::new();
    let mut stage_cmds: Vec<Vec<Value>> = Vec::new();
    let set = |path: String, s: usize, e: usize, spans: &mut SpanIndex| {
        spans.insert(
            path,
            Span {
                file: None,
                start: s,
                end: e,
            },
        );
    };
    for ins in &instrs {
        if ins.cmd == "FROM" {
            let (flags, body) = split_flags(&ins.rest);
            let platform = flags
                .iter()
                .find_map(|f| f.strip_prefix("--platform="))
                .map(str::to_owned);
            let w = words(body);
            let from_raw = w.first().cloned().unwrap_or_default();
            let name = (w.len() >= 3 && w[1].eq_ignore_ascii_case("as")).then(|| w[2].clone());
            let mut m = Map::new();
            m.insert("name".into(), name.map_or(Value::Null, Value::String));
            m.insert(
                "from".into(),
                Value::String(substitute(&from_raw, &global_args)),
            );
            m.insert("from_raw".into(), Value::String(from_raw));
            m.insert(
                "platform".into(),
                platform.map_or(Value::Null, Value::String),
            );
            m.insert("original".into(), Value::String(ins.original.clone()));
            m.insert("start".into(), ins.start.into());
            m.insert("end".into(), ins.end.into());
            stages.push(m);
            stage_cmds.push(Vec::new());
            continue;
        }
        let c = command(ins);
        match stage_cmds.last_mut() {
            None => {
                if ins.cmd == "ARG" {
                    for w in words(&ins.rest) {
                        let (k, v) = w.split_once('=').unwrap_or((w.as_str(), ""));
                        global_args.insert(k.to_owned(), v.to_owned());
                    }
                }
                preamble.push(c);
            }
            Some(list) => list.push(c),
        }
    }
    for (i, c) in preamble.iter().enumerate() {
        let p = push_token("/preamble", &i.to_string());
        set(
            p,
            c["start"].as_u64().unwrap_or(1) as usize,
            c["end"].as_u64().unwrap_or(1) as usize,
            &mut spans,
        );
    }
    let mut out_stages = Vec::new();
    for (si, (mut m, cmds)) in stages.into_iter().zip(stage_cmds).enumerate() {
        let sp = push_token("/stages", &si.to_string());
        let first = m["start"].as_u64().unwrap_or(1) as usize;
        let mut last = m["end"].as_u64().unwrap_or(1) as usize;
        for (ci, c) in cmds.iter().enumerate() {
            let e = c["end"].as_u64().unwrap_or(1) as usize;
            last = last.max(e);
            let cp = push_token(&push_token(&sp, "commands"), &ci.to_string());
            set(cp, c["start"].as_u64().unwrap_or(1) as usize, e, &mut spans);
        }
        m.insert("end".into(), last.into());
        m.insert("commands".into(), Value::Array(cmds));
        set(sp, first, last, &mut spans);
        out_stages.push(Value::Object(m));
    }
    (json!({ "preamble": preamble, "stages": out_stages }), spans)
}
