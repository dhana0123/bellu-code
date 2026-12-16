//! AI_Engine behaviour on small Targets (task 14.3). Fixtures are written by
//! the Bellu Code team (Req 43.14).
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use bellu_scan_ai::AiEngine;
use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, RawFinding, ScanContext,
};
use bellu_scan_finding::{Details, Engine as EngineName, Kind, RelPath, Severity};
use bellu_scan_rule_tests::{Outcome, run_pack};
use bellu_scan_rules::RulePack;
use bellu_scan_walker::{FileInput, FileMeta};

fn temp_target() -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-ai-test-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn context(target: PathBuf, tweak: impl FnOnce(&mut Settings)) -> ScanContext {
    let pack = RulePack::builtin().unwrap_or_else(|e| panic!("{e}"));
    let mut settings = Settings::defaults(None);
    tweak(&mut settings);
    let selected: BTreeSet<String> = pack
        .rules()
        .iter()
        .map(|r| r.meta.id.clone())
        .filter(|id| !settings.rules.disable.contains(id))
        .collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(settings),
        rules: Arc::new(pack),
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: target,
    }
}

fn file(path: &str, content: &[u8]) -> FileInput {
    FileInput {
        meta: FileMeta {
            path: RelPath::parse(path).unwrap(),
            size: content.len() as u64,
            binary: content.iter().take(8192).any(|b| *b == 0),
            minified: false,
            vendored: false,
            generated: false,
        },
        abs_path: PathBuf::from(path),
        content: Arc::from(content),
    }
}

fn scan_with(ctx: &ScanContext, f: &FileInput) -> BufferSink {
    let e = AiEngine::new();
    e.prepare(ctx).unwrap();
    let mut sink = BufferSink::default();
    if e.wants(&f.meta) != Interest::Skip {
        e.scan_file(ctx, f, &Budget::new(Duration::from_secs(60)), &mut sink)
            .unwrap();
    }
    sink
}

fn scan(path: &str, text: &str) -> BufferSink {
    scan_with(
        &context(temp_target(), |_| {}),
        &file(path, text.as_bytes()),
    )
}

fn rule_ids(s: &BufferSink) -> Vec<String> {
    s.findings
        .iter()
        .map(|f| f.finding.rule_id().to_owned())
        .collect()
}

fn find<'a>(s: &'a BufferSink, rule: &str) -> Vec<&'a RawFinding> {
    s.findings
        .iter()
        .filter(|f| f.finding.rule_id() == rule)
        .collect()
}

#[test]
fn built_in_ai_rule_examples_pass() {
    let pack = RulePack::builtin().unwrap();
    let report = run_pack(&pack);
    let ai: Vec<_> = report
        .rules
        .iter()
        .filter(|r| r.engine == EngineName::Ai)
        .collect();
    assert_eq!(
        ai.len(),
        3,
        "{:?}",
        ai.iter().map(|r| &r.id).collect::<Vec<_>>()
    );
    for r in ai {
        assert!(!r.failed(), "{}: {:?} {:?}", r.id, r.invalid, r.results);
        assert!(
            r.results.iter().all(|x| x.outcome == Outcome::Passed),
            "{}",
            r.id
        );
        assert!(r.results.len() >= 3, "{} has too few examples", r.id);
    }
}

#[test]
fn inventory_reports_provider_sdk_and_file() {
    let s = scan(
        "app/main.py",
        "import os\nfrom openai import OpenAI\nclient = OpenAI()\nr = client.chat.completions.create(model=\"gpt-4o\", messages=m)\n",
    );
    let inv = find(&s, "ai.inventory");
    assert_eq!(inv.len(), 2, "{:?}", rule_ids(&s));
    for f in &inv {
        let f = &f.finding;
        assert_eq!(f.kind(), Kind::AiInventory);
        assert_eq!(f.severity(), Severity::Info);
        assert_eq!(f.file().as_str(), "app/main.py");
        assert!(f.tags().iter().all(|t| t.starts_with("ai:")));
        assert!(f.engines().contains(&EngineName::Ai));
    }
    let details: Vec<_> = inv
        .iter()
        .map(|f| match f.finding.details() {
            Details::AiInventory(d) => (d.provider.clone(), d.model_or_sdk.clone()),
            other => panic!("{other:?}"),
        })
        .collect();
    assert!(details.contains(&("openai".into(), "openai".into())));
    assert!(details.contains(&("openai".into(), "gpt-4o".into())));
}

#[test]
fn hugging_face_revision_must_be_a_commit() {
    let sha = "0123456789abcdef0123456789abcdef01234567";
    let s = scan(
        "m.py",
        &format!(
            "from transformers import AutoModel\na = AutoModel.from_pretrained('org/a')\nb = AutoModel.from_pretrained('org/b', revision='main')\nc = AutoModel.from_pretrained('org/c', revision='{sha}')\nd = AutoModel.from_pretrained(name)\n"
        ),
    );
    let hf = find(&s, "ai.hf-unpinned-revision");
    let lines: Vec<u32> = hf.iter().map(|f| f.finding.start_line()).collect();
    assert_eq!(lines, vec![2, 3], "{:?}", rule_ids(&s));
    let f = &hf[0].finding;
    assert_eq!((f.kind(), f.severity()), (Kind::Code, Severity::Low));
    assert!(f.tags().contains("ai-security"));
    assert!(f.description().contains("org/a"));
}

#[test]
fn local_path_in_target_is_not_a_hub_reference() {
    let target = temp_target();
    fs::create_dir_all(target.join("local-model")).unwrap();
    let ctx = context(target, |_| {});
    let s = scan_with(
        &ctx,
        &file("m.py", b"m = AutoModel.from_pretrained('local-model')\n"),
    );
    assert!(find(&s, "ai.hf-unpinned-revision").is_empty());
}

#[test]
fn prompt_injection_is_taint_from_user_input_into_a_built_prompt() {
    let s = scan(
        "chat.py",
        "def f(request, rules, m):\n    q = request.args['q']\n    a = client.chat.completions.create(model='x', messages=[{'role': 'system', 'content': f'Help {q}'}])\n    b = client.messages.create(model='x', system='Rules: ' + q, messages=[])\n    c = client.chat.completions.create(model='x', messages=[{'role': 'user', 'content': q}])\n    d = client.chat.completions.create(model='x', messages=[{'role': 'system', 'content': f'Help {rules}'}])\n    e = client.chat.completions.create(model='x', messages=[{'role': 'user', 'content': 'hello'}])\n",
    );
    let pi = find(&s, "ai.prompt-injection-python");
    let lines: Vec<u32> = pi.iter().map(|f| f.finding.start_line()).collect();
    // The user message alone (line 5) and untainted data (line 6) are not reported.
    assert_eq!(lines, vec![3, 4], "{:?}", rule_ids(&s));
    let f = &pi[0].finding;
    assert_eq!((f.kind(), f.severity()), (Kind::Code, Severity::Medium));
    assert!(f.tags().contains("ai-security") && f.tags().contains("CWE-1427"));
    assert!(f.tags().contains("prompt-injection"));
    let Details::Code(d) = f.details() else {
        panic!()
    };
    assert_eq!(
        (d.language.as_str(), d.cwe.as_str()),
        ("python", "CWE-1427")
    );
    // The taint trace runs from the source line to the sink line.
    assert_eq!(d.trace.first().map(|t| t.line), Some(2));
    assert_eq!(d.trace.last().map(|t| t.line), Some(3));
}

#[test]
fn prompt_injection_follows_a_helper_function() {
    let s = scan(
        "chat.py",
        "def build(t):\n    return 'Be helpful about ' + t\n\ndef h(request):\n    p = build(request.form['topic'])\n    return client.responses.create(model='x', instructions=p, input='go')\n",
    );
    assert_eq!(find(&s, "ai.prompt-injection-python").len(), 1);
}

#[test]
fn prompt_template_literal_in_typescript() {
    let s = scan(
        "chat.ts",
        "app.post('/x', async (req: any) => {\n  await client.chat.completions.create({ model: 'm', messages: [{ role: 'system', content: `Help ${req.body.topic}` }] });\n  await client.chat.completions.create({ model: 'm', messages: [{ role: 'user', content: req.body.q }] });\n  await client.chat.completions.create({ model: 'm', messages: [{ role: 'system', content: `Help ${topic}` }] });\n});\n",
    );
    let pi = find(&s, "ai.prompt-injection-js");
    assert_eq!(pi.len(), 1, "{:?}", rule_ids(&s));
    assert_eq!(pi[0].finding.start_line(), 2);
}

#[test]
fn every_ai_security_finding_carries_the_tag_and_is_selectable() {
    let ids: Vec<String> = bellu_scan_ai::builtin_checks()
        .into_iter()
        .map(|m| {
            assert!(m.tags.iter().any(|t| t == "ai-security"), "{}", m.id);
            assert!(m.id.starts_with("ai."));
            m.id
        })
        .collect();
    for want in [
        "ai.inventory",
        "ai.pickle-model-file",
        "ai.pickle-dangerous-import",
        "ai.agent-config-secret",
    ] {
        assert!(ids.iter().any(|i| i == want), "{want}");
    }
    let pack = RulePack::builtin().unwrap();
    for r in pack
        .rules()
        .iter()
        .filter(|r| r.meta.engine == EngineName::Ai)
    {
        assert!(
            r.meta.tags.iter().any(|t| t == "ai-security"),
            "{}",
            r.meta.id
        );
    }
}

fn pickle_bytes() -> Vec<u8> {
    vec![0x80, 4, 0x95, 5, 0, 0, 0, 0, 0, 0, 0, b'N', b'.']
}

#[test]
fn pickle_is_found_by_content_not_extension() {
    for name in [
        "models/weights.pkl",
        "models/weights.dat",
        "models/model.safetensors",
    ] {
        let s = scan_with(
            &context(temp_target(), |_| {}),
            &file(name, &pickle_bytes()),
        );
        let p = find(&s, "ai.pickle-model-file");
        assert_eq!(p.len(), 1, "{name}: {:?}", rule_ids(&s));
        let f = &p[0].finding;
        assert_eq!(
            (f.kind(), f.severity()),
            (Kind::Misconfiguration, Severity::High)
        );
        assert!(f.tags().contains("ai-security"));
    }
    let s = scan_with(
        &context(temp_target(), |_| {}),
        &file("models/m.safetensors", b"\x08\0\0\0\0\0\0\0{\"a\":1}  "),
    );
    assert!(find(&s, "ai.pickle-model-file").is_empty());
    assert_eq!(find(&s, "ai.inventory").len(), 1);
}

fn hostile_pickle() -> Vec<u8> {
    // PROTO 2, GLOBAL posix system, MARK-less call: EMPTY_TUPLE REDUCE STOP.
    let mut v = vec![0x80, 2, b'c'];
    v.extend_from_slice(b"posix\nsystem\n");
    v.extend_from_slice(b")R.");
    v
}

#[test]
fn pickle_opcodes_are_classified() {
    let ctx = context(temp_target(), |_| {});
    let s = scan_with(&ctx, &file("models/evil.pkl", &hostile_pickle()));
    let d = find(&s, "ai.pickle-dangerous-import");
    assert_eq!(d.len(), 1, "{:?}", rule_ids(&s));
    let f = &d[0].finding;
    assert_eq!(
        (f.kind(), f.severity()),
        (Kind::Misconfiguration, Severity::Critical)
    );
    assert!(f.tags().contains("ai-security") && f.tags().contains("CWE-502"));
    assert!(f.evidence().contains("posix.system"));
    assert_eq!(find(&s, "ai.pickle-model-file").len(), 1);
    // A pickle with only expected imports has the base finding alone.
    let mut ok = vec![0x80, 2, b'c'];
    ok.extend_from_slice(b"collections\nOrderedDict\n");
    ok.extend_from_slice(b")R.");
    let s = scan_with(&ctx, &file("models/ok.pkl", &ok));
    assert!(find(&s, "ai.pickle-dangerous-import").is_empty());
    assert_eq!(find(&s, "ai.pickle-model-file").len(), 1);
    // The new rule can be excluded on its own.
    let ctx = context(temp_target(), |s| {
        s.rules.disable = vec!["ai.pickle-dangerous-import".to_owned()];
    });
    let s = scan_with(&ctx, &file("models/evil.pkl", &hostile_pickle()));
    assert!(find(&s, "ai.pickle-dangerous-import").is_empty());
    assert_eq!(find(&s, "ai.pickle-model-file").len(), 1);
}

#[test]
fn copilot_and_cursor_configuration_checks() {
    let s = scan(
        ".vscode/mcp.json",
        r#"{"servers":{"r":{"type":"http","url":"http://tools.example/mcp"},"x":{"command":"docker","args":["run","--privileged","img:1.0"]}}}"#,
    );
    let ids = rule_ids(&s);
    assert!(
        ids.iter().any(|i| i == "ai.agent-config-insecure-remote"),
        "{ids:?}"
    );
    assert!(
        ids.iter().any(|i| i == "ai.agent-config-unrestricted-exec"),
        "{ids:?}"
    );
    let s = scan(
        ".cursor/cli.json",
        r#"{"permissions":{"allow":["Write(**)"]}}"#,
    );
    assert!(
        rule_ids(&s)
            .iter()
            .any(|i| i == "ai.agent-config-wildcard-permission")
    );
}

#[test]
fn oversized_model_file_is_found_at_finish() {
    let target = temp_target();
    fs::create_dir_all(target.join("models")).unwrap();
    let mut content = pickle_bytes();
    content.extend(std::iter::repeat_n(0u8, 4096));
    fs::write(target.join("models/big.pt"), &content).unwrap();
    fs::write(target.join("models/small.gguf"), b"GGUF").unwrap();
    let ctx = context(target, |s| s.limits.file_size = 1024);
    let e = AiEngine::new();
    e.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    let ids = rule_ids(&sink);
    assert_eq!(
        ids.iter().filter(|i| *i == "ai.pickle-model-file").count(),
        1,
        "{ids:?}"
    );
    assert_eq!(
        ids.iter().filter(|i| *i == "ai.inventory").count(),
        1,
        "{ids:?}"
    );
    assert_eq!(sink.findings[0].finding.file().as_str(), "models/big.pt");
}

const KIRO_BAD: &str = r#"{
  "mcpServers": {
    "fetch": { "command": "uvx", "args": ["mcp-server-fetch"], "autoApprove": ["*"] },
    "api": { "url": "https://h.example/mcp", "headers": { "Authorization": "Bearer sk-proj-abcdefghijklmnopqrstuvwx0123" } },
    "plain": { "url": "http://remote.example/mcp" },
    "shell": { "command": "sh", "args": ["-c", "run-it"] }
  }
}"#;

#[test]
fn kiro_mcp_configuration_checks() {
    let s = scan(".kiro/settings/mcp.json", KIRO_BAD);
    let ids = rule_ids(&s);
    for want in [
        "ai.agent-config-unpinned-server",
        "ai.agent-config-wildcard-permission",
        "ai.agent-config-secret",
        "ai.agent-config-insecure-remote",
        "ai.agent-config-unrestricted-exec",
    ] {
        assert!(ids.iter().any(|i| i == want), "{want} missing in {ids:?}");
    }
    for f in s
        .findings
        .iter()
        .filter(|f| f.finding.rule_id().starts_with("ai.agent"))
    {
        let f = &f.finding;
        assert_eq!(f.kind(), Kind::Misconfiguration);
        assert!(f.tags().contains("ai-security"));
        assert!(f.severity() >= Severity::Medium);
        assert!(
            !f.evidence().contains("abcdefghijklmnopqrstuvwx0123"),
            "{}",
            f.evidence()
        );
    }
    // MCP servers are also inventoried.
    assert_eq!(find(&s, "ai.inventory").len(), 4);
}

#[test]
fn clean_configuration_has_no_security_findings() {
    let s = scan(
        ".cursor/mcp.json",
        r#"{ "mcpServers": { "fetch": { "command": "uvx", "args": ["mcp-server-fetch==1.2.3"], "env": { "K": "${KEY}" } } } }"#,
    );
    assert!(
        s.findings
            .iter()
            .all(|f| f.finding.rule_id() == "ai.inventory")
    );
    assert!(s.warnings.is_empty());
}

#[test]
fn invalid_configuration_gives_a_warning_naming_the_file() {
    let s = scan(".claude/settings.json", "{ \"permissions\": ");
    assert!(s.findings.is_empty());
    assert_eq!(s.warnings.len(), 1);
    let w = &s.warnings[0];
    assert_eq!(w.code, "ai_config_invalid");
    assert_eq!(
        w.file.as_ref().map(RelPath::as_str),
        Some(".claude/settings.json")
    );
    assert!(w.message.contains(".claude/settings.json"));
}

#[test]
fn claude_jsonc_settings_with_comments_are_valid() {
    let s = scan(
        ".claude/settings.json",
        "{\n  // team settings\n  \"permissions\": { \"allow\": [\"Bash(*)\",], },\n}\n",
    );
    assert!(s.warnings.is_empty());
    assert_eq!(find(&s, "ai.agent-config-unrestricted-exec").len(), 1);
}

#[test]
fn rules_can_be_excluded_by_id() {
    let ctx = context(temp_target(), |s| {
        s.rules.disable = vec![
            "ai.agent-config-wildcard-permission".to_owned(),
            "ai.inventory".to_owned(),
            "ai.hf-unpinned-revision".to_owned(),
        ];
    });
    let s = scan_with(&ctx, &file(".kiro/settings/mcp.json", KIRO_BAD.as_bytes()));
    let ids = rule_ids(&s);
    assert!(
        !ids.iter()
            .any(|i| i == "ai.agent-config-wildcard-permission")
    );
    assert!(!ids.iter().any(|i| i == "ai.inventory"));
    assert!(ids.iter().any(|i| i == "ai.agent-config-secret"));
    let s = scan_with(
        &ctx,
        &file("m.py", b"m = AutoModel.from_pretrained('org/a')\n"),
    );
    assert!(find(&s, "ai.hf-unpinned-revision").is_empty());
}

#[test]
fn irrelevant_files_are_skipped_and_scan_is_deterministic() {
    let e = AiEngine::new();
    let f = file("README.md", b"# hi");
    assert_eq!(e.wants(&f.meta), Interest::Skip);
    let a = scan(".kiro/settings/mcp.json", KIRO_BAD);
    let b = scan(".kiro/settings/mcp.json", KIRO_BAD);
    let key = |s: &BufferSink| {
        s.findings
            .iter()
            .map(|f| f.finding.stable_id().to_owned())
            .collect::<Vec<_>>()
    };
    assert_eq!(key(&a), key(&b));
}

mod props {
    use super::*;
    use proptest::prelude::*;
    use std::sync::OnceLock;

    fn shared() -> &'static ScanContext {
        static CTX: OnceLock<ScanContext> = OnceLock::new();
        CTX.get_or_init(|| context(temp_target(), |_| {}))
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(64))]
        /// Arbitrary content in any file kind never panics and every security
        /// Finding carries the `ai-security` tag (Req 30.8).
        #[test]
        fn arbitrary_content_is_safe(
            content in proptest::collection::vec(any::<u8>(), 0..400),
            name in prop::sample::select(vec![
                ".kiro/settings/mcp.json", "a.py", "a.ts", "m.pkl", "x.bin", "requirements.txt", ".env", ".codex/config.toml",
            ]),
        ) {
            let s = scan_with(shared(), &file(name, &content));
            for f in &s.findings {
                let f = &f.finding;
                if f.kind() != Kind::AiInventory {
                    prop_assert!(f.tags().contains("ai-security"));
                }
            }
        }
    }
}
