//! Ruby `Gemfile.lock` (Req 11.6).
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "gem";

/// `name (version)` or `name (constraint)!` split into name and the text in
/// parentheses.
fn split_paren(s: &str) -> Option<(&str, &str)> {
    let s = s.trim().trim_end_matches('!');
    let open = s.find(" (")?;
    let inner = s[open + 2..].strip_suffix(')')?;
    Some((&s[..open], inner))
}

pub fn parse_lock(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let mut section = String::new();
    let mut in_specs = false;
    let mut current: Option<String> = None;
    let mut by_name: HashMap<String, String> = HashMap::new();
    let mut edges: Vec<(String, String)> = Vec::new();
    let mut direct: Vec<String> = Vec::new();
    let mut has_dependencies = false;
    let mut local_section = false;
    for (i, line) in text.lines().enumerate() {
        if line.trim().is_empty() {
            in_specs = false;
            continue;
        }
        let indent = line.len() - line.trim_start().len();
        if indent == 0 {
            section = line.trim().to_owned();
            in_specs = false;
            local_section = section == "PATH";
            if section == "DEPENDENCIES" {
                has_dependencies = true;
            }
            continue;
        }
        let t = line.trim();
        match section.as_str() {
            "GEM" | "GIT" | "PATH" => {
                if t == "specs:" {
                    in_specs = true;
                } else if in_specs && indent == 4 {
                    let Some((name, ver)) = split_paren(t) else {
                        b.fail(format!("line {}: malformed spec {t:?}", i + 1));
                        current = None;
                        continue;
                    };
                    if local_section {
                        current = None;
                        continue;
                    }
                    // Platform gems end in `-x86_64-linux` and the like.
                    let ver = ver.split('-').next().unwrap_or(ver);
                    let pkg = RawPkg::new(ECO, name, ver, Relationship::Transitive);
                    by_name.insert(name.to_owned(), pkg.id.clone());
                    current = Some(pkg.id.clone());
                    b.add(pkg);
                } else if in_specs
                    && indent == 6
                    && let Some(from) = &current
                {
                    let name = t.split([' ', '(']).next().unwrap_or(t);
                    edges.push((from.clone(), name.to_owned()));
                }
            }
            "DEPENDENCIES" => {
                let name = t
                    .trim_end_matches('!')
                    .split([' ', '('])
                    .next()
                    .unwrap_or(t);
                direct.push(name.to_owned());
            }
            _ => {}
        }
    }
    for (from, dep) in edges {
        if let Some(to) = by_name.get(&dep) {
            b.edge(&from, to);
        }
    }
    if has_dependencies {
        for d in direct {
            if let Some(id) = by_name.get(&d)
                && let Some(p) = b.get_mut(id)
            {
                p.rel = Relationship::Direct;
            }
        }
    } else {
        let ids: Vec<String> = b.ids().to_vec();
        for id in ids {
            if let Some(p) = b.get_mut(&id) {
                p.rel = Relationship::Unknown;
            }
        }
    }
    b
}
