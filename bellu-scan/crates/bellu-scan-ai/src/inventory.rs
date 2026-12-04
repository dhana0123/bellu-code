//! AI inventory (Req 30.1, 30.2): which AI SDKs, models, agents, tools, MCP
//! servers, vector stores and model files a Target uses.
//!
//! Four sources: import statements in code, dependency names in manifests,
//! environment variable names in configuration (the name only, never a
//! value), and model file names. The tables are the Bellu Code team's own;
//! the `aiinv` signature table of the Go adapter is ported into
//! [`FRAMEWORK_SIGNATURES`] so coverage is at least what it was.
use std::collections::BTreeMap;
use std::sync::OnceLock;

use regex::Regex;

/// What kind of thing was found; becomes the tag `ai:<asset>`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Asset {
    Sdk,
    Model,
    Agent,
    Tool,
    McpServer,
    VectorStore,
}

impl Asset {
    pub(crate) fn tag(self) -> &'static str {
        match self {
            Asset::Sdk => "ai:sdk",
            Asset::Model => "ai:model",
            Asset::Agent => "ai:agent",
            Asset::Tool => "ai:tool",
            Asset::McpServer => "ai:mcp-server",
            Asset::VectorStore => "ai:vector-store",
        }
    }
}

/// One inventory entry at its first line in a file.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Hit {
    pub provider: String,
    pub name: String,
    pub asset: Asset,
    pub line: u32,
    pub evidence: String,
}

/// An SDK, by the names it has in each ecosystem. A python key ending in `_`
/// matches any module that starts with it. A js key ending in `/` matches any
/// package of that scope.
struct Sdk {
    provider: &'static str,
    asset: Asset,
    py: &'static [&'static str],
    js: &'static [&'static str],
    go: &'static [&'static str],
    java: &'static [&'static str],
    env: &'static [&'static str],
}

const fn sdk(
    provider: &'static str,
    py: &'static [&'static str],
    js: &'static [&'static str],
    go: &'static [&'static str],
    java: &'static [&'static str],
    env: &'static [&'static str],
) -> Sdk {
    Sdk {
        provider,
        asset: Asset::Sdk,
        py,
        js,
        go,
        java,
        env,
    }
}

const fn store(
    provider: &'static str,
    py: &'static [&'static str],
    js: &'static [&'static str],
    go: &'static [&'static str],
) -> Sdk {
    Sdk {
        provider,
        asset: Asset::VectorStore,
        py,
        js,
        go,
        java: &[],
        env: &[],
    }
}

const SDKS: &[Sdk] = &[
    sdk(
        "openai",
        &["openai"],
        &["openai"],
        &[
            "github.com/openai/openai-go",
            "github.com/sashabaranov/go-openai",
        ],
        &["com.openai", "com.theokanning.openai"],
        &["OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID"],
    ),
    sdk(
        "azure-openai",
        &[],
        &["@azure/openai"],
        &["github.com/azure/azure-sdk-for-go/sdk/ai/azopenai"],
        &["com.azure.ai.openai"],
        &["AZURE_OPENAI_API_KEY", "AZURE_OPENAI_ENDPOINT"],
    ),
    sdk(
        "anthropic",
        &["anthropic"],
        &[
            "@anthropic-ai/sdk",
            "@anthropic-ai/bedrock-sdk",
            "@anthropic-ai/vertex-sdk",
        ],
        &["github.com/anthropics/anthropic-sdk-go"],
        &["com.anthropic"],
        &["ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"],
    ),
    sdk(
        "google",
        &[
            "google.generativeai",
            "google.genai",
            "vertexai",
            "google.cloud.aiplatform",
        ],
        &[
            "@google/generative-ai",
            "@google/genai",
            "@google-cloud/vertexai",
        ],
        &[
            "google.golang.org/genai",
            "github.com/google/generative-ai-go",
            "cloud.google.com/go/vertexai",
        ],
        &["com.google.genai", "com.google.cloud.vertexai"],
        &["GEMINI_API_KEY", "GOOGLE_GENAI_USE_VERTEXAI"],
    ),
    sdk(
        "aws-bedrock",
        &[],
        &[
            "@aws-sdk/client-bedrock-runtime",
            "@aws-sdk/client-bedrock-agent-runtime",
        ],
        &["github.com/aws/aws-sdk-go-v2/service/bedrockruntime"],
        &["software.amazon.awssdk.services.bedrockruntime"],
        &[],
    ),
    sdk(
        "mistral",
        &["mistralai"],
        &["@mistralai/mistralai"],
        &["github.com/gage-technologies/mistral-go"],
        &[],
        &["MISTRAL_API_KEY"],
    ),
    sdk(
        "cohere",
        &["cohere"],
        &["cohere-ai"],
        &["github.com/cohere-ai/cohere-go"],
        &["com.cohere"],
        &["COHERE_API_KEY", "CO_API_KEY"],
    ),
    sdk(
        "groq",
        &["groq"],
        &["groq-sdk"],
        &[],
        &[],
        &["GROQ_API_KEY"],
    ),
    sdk(
        "replicate",
        &["replicate"],
        &["replicate"],
        &[],
        &[],
        &["REPLICATE_API_TOKEN"],
    ),
    sdk(
        "together",
        &["together"],
        &["together-ai"],
        &[],
        &[],
        &["TOGETHER_API_KEY"],
    ),
    sdk(
        "fireworks",
        &["fireworks"],
        &[],
        &[],
        &[],
        &["FIREWORKS_API_KEY"],
    ),
    sdk(
        "voyage",
        &["voyageai"],
        &["voyageai"],
        &[],
        &[],
        &["VOYAGE_API_KEY"],
    ),
    sdk("perplexity", &[], &[], &[], &[], &["PERPLEXITY_API_KEY"]),
    sdk("deepseek", &[], &[], &[], &[], &["DEEPSEEK_API_KEY"]),
    sdk("xai", &["xai_sdk"], &[], &[], &[], &["XAI_API_KEY"]),
    sdk("openrouter", &[], &[], &[], &[], &["OPENROUTER_API_KEY"]),
    sdk(
        "huggingface",
        &[
            "transformers",
            "huggingface_hub",
            "diffusers",
            "sentence_transformers",
            "datasets",
            "peft",
            "optimum",
        ],
        &[
            "@huggingface/inference",
            "@huggingface/transformers",
            "@xenova/transformers",
            "@huggingface/hub",
        ],
        &[],
        &["ai.djl.huggingface"],
        &[
            "HF_TOKEN",
            "HUGGINGFACE_API_KEY",
            "HUGGING_FACE_HUB_TOKEN",
            "HUGGINGFACEHUB_API_TOKEN",
        ],
    ),
    sdk(
        "langchain",
        &["langchain", "langchain_"],
        &["langchain", "@langchain/"],
        &["github.com/tmc/langchaingo"],
        &["dev.langchain4j"],
        &["LANGCHAIN_API_KEY", "LANGSMITH_API_KEY"],
    ),
    sdk("langgraph", &["langgraph"], &[], &[], &[], &[]),
    sdk(
        "llamaindex",
        &["llama_index"],
        &["llamaindex"],
        &[],
        &[],
        &["LLAMA_CLOUD_API_KEY"],
    ),
    sdk("crewai", &["crewai"], &[], &[], &[], &[]),
    sdk(
        "autogen",
        &["autogen", "autogen_agentchat", "autogen_core"],
        &[],
        &[],
        &[],
        &[],
    ),
    sdk("litellm", &["litellm"], &[], &[], &[], &[]),
    sdk(
        "ollama",
        &["ollama"],
        &["ollama"],
        &["github.com/ollama/ollama"],
        &[],
        &["OLLAMA_HOST"],
    ),
    sdk("vercel-ai-sdk", &[], &["@ai-sdk/"], &[], &[], &[]),
    sdk(
        "mcp",
        &["mcp", "fastmcp"],
        &["@modelcontextprotocol/sdk"],
        &[
            "github.com/mark3labs/mcp-go",
            "github.com/modelcontextprotocol/go-sdk",
        ],
        &["io.modelcontextprotocol"],
        &[],
    ),
    sdk("pytorch", &["torch"], &[], &[], &[], &[]),
    sdk(
        "tensorflow",
        &["tensorflow", "keras"],
        &["@tensorflow/tfjs"],
        &[],
        &[],
        &[],
    ),
    sdk(
        "onnx",
        &["onnxruntime", "onnx"],
        &["onnxruntime-node", "onnxruntime-web"],
        &[],
        &[],
        &[],
    ),
    store(
        "chroma",
        &["chromadb"],
        &["chromadb"],
        &["github.com/amikos-tech/chroma-go"],
    ),
    store(
        "pinecone",
        &["pinecone"],
        &["@pinecone-database/pinecone"],
        &["github.com/pinecone-io/go-pinecone"],
    ),
    store(
        "qdrant",
        &["qdrant_client"],
        &["@qdrant/js-client-rest", "@qdrant/qdrant-js"],
        &["github.com/qdrant/go-client"],
    ),
    store(
        "weaviate",
        &["weaviate"],
        &["weaviate-client"],
        &["github.com/weaviate/weaviate-go-client"],
    ),
    store("milvus", &["pymilvus"], &["@zilliz/milvus2-sdk-node"], &[]),
    store("faiss", &["faiss"], &["faiss-node"], &[]),
    store(
        "pgvector",
        &["pgvector"],
        &["pgvector"],
        &["github.com/pgvector/pgvector-go"],
    ),
    store("lancedb", &["lancedb"], &["@lancedb/lancedb"], &[]),
];

/// Agent, tool, MCP server and vector store call shapes ported from the
/// `aiinv` signature table. `(id, provider, asset, languages, regex)`; the
/// name is capture group 1 when the regex has one, otherwise the id.
const FRAMEWORK_SIGNATURES: &[(&str, &str, Asset, &[&str], &str)] = &[
    (
        "langchain-agent",
        "langchain",
        Asset::Agent,
        &["py"],
        r"create_(?:react|openai_tools|tool_calling)_agent\(|AgentExecutor\(",
    ),
    (
        "langgraph-agent",
        "langgraph",
        Asset::Agent,
        &["py"],
        r"StateGraph\(",
    ),
    (
        "crewai-agent",
        "crewai",
        Asset::Agent,
        &["py"],
        r"\bAgent\(\s*role\s*=",
    ),
    (
        "autogen-agent",
        "autogen",
        Asset::Agent,
        &["py"],
        r"\b(?:AssistantAgent|ConversableAgent)\(",
    ),
    (
        "openai-agents",
        "openai",
        Asset::Agent,
        &["py"],
        r"from agents import .*\bAgent\b",
    ),
    (
        "langchain-tool",
        "langchain",
        Asset::Tool,
        &["py"],
        r"@tool\b",
    ),
    (
        "function-tool",
        "openai",
        Asset::Tool,
        &["py"],
        r"@function_tool\b",
    ),
    (
        "structured-tool",
        "langchain",
        Asset::Tool,
        &["py"],
        r"StructuredTool\.from_function\(",
    ),
    (
        "mcp-server-py",
        "mcp",
        Asset::McpServer,
        &["py"],
        r#"FastMCP\(\s*["']([^"']+)["']"#,
    ),
    (
        "mcp-server-ts",
        "mcp",
        Asset::McpServer,
        &["js", "ts"],
        r"new McpServer\(",
    ),
    (
        "chroma",
        "chroma",
        Asset::VectorStore,
        &["py"],
        r"chromadb\.(?:Client|PersistentClient|HttpClient)\(",
    ),
    (
        "pinecone",
        "pinecone",
        Asset::VectorStore,
        &["py"],
        r"\bPinecone\(",
    ),
    (
        "qdrant",
        "qdrant",
        Asset::VectorStore,
        &["py"],
        r"\bQdrantClient\(",
    ),
    (
        "faiss",
        "faiss",
        Asset::VectorStore,
        &["py"],
        r"faiss\.(?:read_index|Index\w+)\(",
    ),
    (
        "bedrock-runtime",
        "aws-bedrock",
        Asset::Sdk,
        &["py"],
        r#"["'](bedrock(?:-agent)?-runtime)["']"#,
    ),
];

/// Hosted model id prefixes, lower case, and the provider they name.
const MODEL_PREFIXES: &[(&str, &str)] = &[
    ("gpt-", "openai"),
    ("chatgpt-", "openai"),
    ("text-embedding-", "openai"),
    ("claude-", "anthropic"),
    ("anthropic.claude", "anthropic"),
    ("us.anthropic.", "anthropic"),
    ("eu.anthropic.", "anthropic"),
    ("gemini-", "google"),
    ("models/gemini-", "google"),
    ("gemma-", "google"),
    ("llama-", "meta"),
    ("llama2", "meta"),
    ("llama3", "meta"),
    ("meta.llama", "meta"),
    ("meta-llama/", "huggingface"),
    ("mistral-", "mistral"),
    ("open-mistral", "mistral"),
    ("mixtral-", "mistral"),
    ("codestral", "mistral"),
    ("mistralai/", "huggingface"),
    ("deepseek-", "deepseek"),
    ("deepseek-ai/", "huggingface"),
    ("qwen", "alibaba"),
    ("grok-", "xai"),
    ("command-", "cohere"),
    ("amazon.titan", "amazon"),
    ("amazon.nova", "amazon"),
    ("phi-", "microsoft"),
    ("sonar", "perplexity"),
    ("sentence-transformers/", "huggingface"),
];

struct Res {
    py_import: Regex,
    js_import: Regex,
    go_import: Regex,
    java_import: Regex,
    py_dep_list: Regex,
    py_dep_table: Regex,
    py_dep_req: Regex,
    json_dep: Regex,
    go_mod: Regex,
    pom_group: Regex,
    gradle_dep: Regex,
    env_name: Regex,
    model_id: Regex,
    frameworks: Vec<(Regex, usize)>,
}

fn res() -> &'static Res {
    static R: OnceLock<Res> = OnceLock::new();
    R.get_or_init(|| {
        let re = |p: &str| Regex::new(p).expect("static regex");
        Res {
            py_import: re(r"^\s*(?:from|import)\s+([A-Za-z_][\w.]*)"),
            js_import: re(
                r#"(?:\bfrom\s+|\brequire\(\s*|\bimport\(\s*|\bimport\s+)["']([^"']+)["']"#,
            ),
            go_import: re(r#"^\s*(?:import\s+)?(?:[\w.]+\s+)?"([\w.\-]+/[\w./\-]+)"\s*$"#),
            java_import: re(r"^\s*import\s+(?:static\s+)?([\w.]+)\s*;"),
            py_dep_list: re(
                r#"^\s*["']([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[^\]]*\])?\s*(?:[=<>~!;,"'@]|$)"#,
            ),
            py_dep_table: re(r"^\s*([A-Za-z0-9][A-Za-z0-9._-]*)\s*="),
            py_dep_req: re(r"^\s*([A-Za-z0-9][A-Za-z0-9._-]*)"),
            json_dep: re(r#""((?:@[\w.\-]+/)?[\w.\-]+)"\s*:\s*""#),
            go_mod: re(r"^\s*(?:require\s+)?([\w.\-]+/[\w./\-]+)\s+v"),
            pom_group: re(r"<groupId>\s*([\w.]+)\s*</groupId>"),
            gradle_dep: re(r#"["']([\w.]+):[\w.\-]+(?::[\w.\-+]+)?["']"#),
            env_name: re(r"\b([A-Z][A-Z0-9_]{3,})\b"),
            model_id: re(
                r#"(?i)\b(?:model|model_name|model_id|modelid|llm_model|chat_model)\b["']?\s*(?:=|:|=>)\s*["']([A-Za-z0-9][A-Za-z0-9._:/@\-]{2,100})["']"#,
            ),
            frameworks: FRAMEWORK_SIGNATURES
                .iter()
                .enumerate()
                .map(|(i, s)| (re(s.4), i))
                .collect(),
        }
    })
}

/// Kind of text file, for choosing which sources apply.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum TextKind {
    Python,
    Js,
    Go,
    Java,
    /// `requirements*.txt`, `pyproject.toml`, `Pipfile`.
    PyManifest(PyManifest),
    PackageJson,
    GoMod,
    Pom,
    Gradle,
    /// `.env*`, YAML, TOML, INI, Dockerfile, Terraform: env var names.
    Config,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum PyManifest {
    Requirements,
    Pyproject,
}

/// The kind of text file at `path` (lower case, `/` separated), if any.
pub(crate) fn text_kind(path: &str) -> Option<TextKind> {
    let name = path.rsplit('/').next().unwrap_or(path);
    let ext = name.rsplit_once('.').map(|(_, e)| e).unwrap_or("");
    if name.ends_with(".lock") || name.ends_with("-lock.json") || name == "go.sum" {
        return None;
    }
    Some(match name {
        "package.json" => TextKind::PackageJson,
        "go.mod" => TextKind::GoMod,
        "pom.xml" => TextKind::Pom,
        "build.gradle" | "build.gradle.kts" => TextKind::Gradle,
        "pyproject.toml" | "pipfile" => TextKind::PyManifest(PyManifest::Pyproject),
        n if n.starts_with("requirements") && ext == "txt" => {
            TextKind::PyManifest(PyManifest::Requirements)
        }
        n if n.starts_with(".env") || n.ends_with(".env") || n.starts_with("dockerfile") => {
            TextKind::Config
        }
        _ => match ext {
            "py" => TextKind::Python,
            "js" | "mjs" | "cjs" | "jsx" | "ts" | "tsx" | "mts" | "cts" => TextKind::Js,
            "go" => TextKind::Go,
            "java" | "kt" => TextKind::Java,
            "yml" | "yaml" | "toml" | "ini" | "cfg" | "properties" | "tf" => TextKind::Config,
            _ => return None,
        },
    })
}

fn norm_py(s: &str) -> String {
    s.to_lowercase().replace(['-', '.'], "_")
}

fn path_prefix(module: &str, key: &str, sep: char) -> bool {
    module == key
        || module
            .strip_prefix(key)
            .is_some_and(|rest| rest.starts_with(sep))
}

fn js_root(spec: &str) -> &str {
    let spec = spec.strip_prefix("node:").unwrap_or(spec);
    let mut it = spec.splitn(3, '/');
    let first = it.next().unwrap_or(spec);
    if first.starts_with('@') {
        let end = first.len() + 1 + it.next().map_or(0, str::len);
        spec.get(..end.min(spec.len())).unwrap_or(spec)
    } else {
        first
    }
}

/// Provider and reported name for a python module path (`a.b.c`).
fn match_py_module(module: &str) -> Option<(&'static Sdk, String)> {
    for s in SDKS {
        for key in s.py {
            if let Some(prefix) = key.strip_suffix('_') {
                let first = module.split('.').next().unwrap_or(module);
                if first.starts_with(&format!("{prefix}_")) {
                    return Some((s, first.to_owned()));
                }
            } else if path_prefix(module, key, '.') {
                return Some((s, (*key).to_owned()));
            }
        }
    }
    None
}

fn match_js_package(spec: &str) -> Option<(&'static Sdk, String)> {
    if spec.starts_with('.') || spec.starts_with('/') {
        return None;
    }
    let root = js_root(spec);
    for s in SDKS {
        for key in s.js {
            if let Some(scope) = key.strip_suffix('/') {
                if root.starts_with(&format!("{scope}/")) {
                    return Some((s, root.to_owned()));
                }
            } else if root == *key {
                return Some((s, (*key).to_owned()));
            }
        }
    }
    None
}

fn match_go(module: &str) -> Option<(&'static Sdk, String)> {
    let lower = module.to_lowercase();
    for s in SDKS {
        for key in s.go {
            if path_prefix(&lower, key, '/') {
                return Some((s, (*key).to_owned()));
            }
        }
    }
    None
}

fn match_java(module: &str) -> Option<(&'static Sdk, String)> {
    for s in SDKS {
        for key in s.java {
            if path_prefix(module, key, '.') {
                return Some((s, (*key).to_owned()));
            }
        }
    }
    None
}

/// Python distribution name from a manifest (`google-generativeai`).
fn match_py_dist(dist: &str) -> Option<(&'static Sdk, String)> {
    let d = norm_py(dist);
    for s in SDKS {
        for key in s.py {
            let nk = norm_py(key);
            if let Some(prefix) = nk.strip_suffix('_') {
                if d.starts_with(&format!("{prefix}_")) {
                    return Some((s, d.replace('_', "-")));
                }
            } else if d == nk || d.starts_with(&format!("{nk}_")) {
                return Some((s, dist.to_lowercase()));
            }
        }
    }
    None
}

fn env_owner(name: &str) -> Option<&'static Sdk> {
    SDKS.iter().find(|s| s.env.contains(&name))
}

/// Provider for a hosted model id, from its prefix.
pub(crate) fn model_provider(id: &str) -> Option<&'static str> {
    let l = id.to_lowercase();
    if let Some((_, p)) = MODEL_PREFIXES.iter().find(|(pre, _)| l.starts_with(pre)) {
        return Some(p);
    }
    let b = l.as_bytes();
    // o1, o3, o4 reasoning models: `o3`, `o3-mini`, `o4-mini-2025-04-16`.
    if b.len() >= 2
        && b[0] == b'o'
        && matches!(b[1], b'1' | b'3' | b'4')
        && (b.len() == 2 || b[2] == b'-')
    {
        return Some("openai");
    }
    None
}

struct Collector {
    hits: BTreeMap<(String, String), Hit>,
}

impl Collector {
    fn add(&mut self, provider: &str, name: &str, asset: Asset, line: usize, evidence: &str) {
        let key = (provider.to_owned(), name.to_owned());
        let line = u32::try_from(line).unwrap_or(u32::MAX).max(1);
        let hit = Hit {
            provider: provider.to_owned(),
            name: name.to_owned(),
            asset,
            line,
            evidence: evidence.trim().chars().take(200).collect(),
        };
        self.hits
            .entry(key)
            .and_modify(|h| {
                if line < h.line {
                    *h = hit.clone();
                }
            })
            .or_insert(hit);
    }
}

fn lang_code(kind: TextKind) -> Option<&'static str> {
    match kind {
        TextKind::Python => Some("py"),
        TextKind::Js => Some("js"),
        _ => None,
    }
}

/// Scans one text file. Results are one hit per `(provider, name)`, at the
/// first line, sorted by provider and name.
pub(crate) fn scan_text(kind: TextKind, path: &str, text: &str) -> Vec<Hit> {
    let r = res();
    let mut c = Collector {
        hits: BTreeMap::new(),
    };
    let is_ts = path.ends_with(".ts") || path.ends_with(".tsx");
    let code_lang = lang_code(kind);
    let wants_models = matches!(
        kind,
        TextKind::Python | TextKind::Js | TextKind::Go | TextKind::Java | TextKind::Config
    );
    for (i, line) in text.lines().enumerate() {
        let n = i + 1;
        if line.len() > 2000 {
            continue;
        }
        match kind {
            TextKind::Python => {
                if let Some(m) = r.py_import.captures(line).and_then(|c| c.get(1))
                    && let Some((s, name)) = match_py_module(m.as_str())
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::Js => {
                for m in r.js_import.captures_iter(line) {
                    if let Some((s, name)) = match_js_package(&m[1]) {
                        c.add(s.provider, &name, s.asset, n, line);
                    }
                }
            }
            TextKind::Go => {
                if let Some(m) = r.go_import.captures(line)
                    && let Some((s, name)) = match_go(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::Java => {
                if let Some(m) = r.java_import.captures(line)
                    && let Some((s, name)) = match_java(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::PyManifest(which) => {
                let t = line.trim_start();
                if t.starts_with('#') || t.starts_with('-') {
                    continue;
                }
                let cap = match which {
                    PyManifest::Requirements => r.py_dep_req.captures(line),
                    PyManifest::Pyproject => r
                        .py_dep_list
                        .captures(line)
                        .or_else(|| r.py_dep_table.captures(line)),
                };
                if let Some(m) = cap.and_then(|c| c.get(1))
                    && let Some((s, name)) = match_py_dist(m.as_str())
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::PackageJson => {
                if let Some(m) = r.json_dep.captures(line)
                    && let Some((s, name)) = match_js_package(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::GoMod => {
                if let Some(m) = r.go_mod.captures(line)
                    && let Some((s, name)) = match_go(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::Pom => {
                if let Some(m) = r.pom_group.captures(line)
                    && let Some((s, name)) = match_java(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::Gradle => {
                if let Some(m) = r.gradle_dep.captures(line)
                    && let Some((s, name)) = match_java(&m[1])
                {
                    c.add(s.provider, &name, s.asset, n, line);
                }
            }
            TextKind::Config => {
                for m in r.env_name.captures_iter(line) {
                    if let Some(s) = env_owner(&m[1]) {
                        // The variable name only: the line may hold the value.
                        c.add(s.provider, &m[1], Asset::Sdk, n, &m[1]);
                    }
                }
            }
        }
        if let Some(lang) = code_lang {
            for (re, idx) in &r.frameworks {
                let (id, provider, asset, langs, _) = FRAMEWORK_SIGNATURES[*idx];
                let lang_ok = langs.contains(&lang) || (is_ts && langs.contains(&"ts"));
                if !lang_ok {
                    continue;
                }
                if let Some(m) = re.captures(line) {
                    let name = m.get(1).map_or(id, |g| g.as_str());
                    c.add(provider, name, asset, n, line);
                }
            }
        }
        if wants_models {
            for m in r.model_id.captures_iter(line) {
                if let Some(p) = model_provider(&m[1]) {
                    let whole = m.get(0).map_or("", |w| w.as_str());
                    c.add(p, &m[1], Asset::Model, n, whole);
                }
            }
        }
    }
    c.hits.into_values().collect()
}

/// Extensions of model files and the format they hold.
const MODEL_EXTENSIONS: &[&str] = &[
    "gguf",
    "safetensors",
    "onnx",
    "pt",
    "pth",
    "ckpt",
    "pkl",
    "pickle",
    "joblib",
];

/// `.bin` files that model libraries write.
fn model_bin_name(name: &str) -> bool {
    name.starts_with("pytorch_model")
        || name.starts_with("ggml-")
        || name == "adapter_model.bin"
        || name.starts_with("tf_model")
}

/// The file name of a model file, when `path` names one.
pub(crate) fn model_file_name(path: &str) -> Option<String> {
    let name = path.rsplit('/').next().unwrap_or(path);
    let lower = name.to_lowercase();
    let ext = lower.rsplit_once('.').map(|(_, e)| e)?;
    let is_model = MODEL_EXTENSIONS.contains(&ext) || (ext == "bin" && model_bin_name(&lower));
    is_model.then(|| name.to_owned())
}

/// True for model file names that may hold a compressed pickle.
pub(crate) fn may_wrap_pickle(path: &str) -> bool {
    let lower = path.to_lowercase();
    [
        "joblib", "pkl", "pickle", "bin", "pt", "pth", "ckpt", "sav", "model", "dat",
    ]
    .iter()
    .any(|e| lower.ends_with(&format!(".{e}")))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn names(kind: TextKind, path: &str, text: &str) -> Vec<(String, String, Asset)> {
        scan_text(kind, path, text)
            .into_iter()
            .map(|h| (h.provider, h.name, h.asset))
            .collect()
    }

    #[test]
    fn python_imports_give_provider_and_sdk() {
        let t = "import os\nfrom openai import OpenAI\nimport anthropic\nfrom langchain_openai import ChatOpenAI\nimport google.generativeai as genai\nfrom openai import AsyncOpenAI\n";
        let got = names(TextKind::Python, "a.py", t);
        assert!(got.contains(&("openai".into(), "openai".into(), Asset::Sdk)));
        assert!(got.contains(&("anthropic".into(), "anthropic".into(), Asset::Sdk)));
        assert!(got.contains(&("langchain".into(), "langchain_openai".into(), Asset::Sdk)));
        assert!(got.contains(&("google".into(), "google.generativeai".into(), Asset::Sdk)));
        // One hit per (provider, sdk), at the first line.
        let hits = scan_text(TextKind::Python, "a.py", t);
        assert_eq!(hits.iter().filter(|h| h.provider == "openai").count(), 1);
        assert_eq!(
            hits.iter().find(|h| h.provider == "openai").unwrap().line,
            2
        );
    }

    #[test]
    fn js_go_java_imports() {
        let js = "import OpenAI from 'openai';\nconst a = require(\"@anthropic-ai/sdk\");\nimport { x } from './local';\nimport { y } from '@langchain/core/messages';\n";
        let got = names(TextKind::Js, "a.ts", js);
        assert_eq!(got.len(), 3, "{got:?}");
        let go = "import (\n\t\"fmt\"\n\topenai \"github.com/openai/openai-go\"\n)\n";
        assert_eq!(names(TextKind::Go, "a.go", go).len(), 1);
        let java = "import com.openai.client.OpenAIClient;\nimport java.util.List;\n";
        assert_eq!(names(TextKind::Java, "A.java", java).len(), 1);
    }

    #[test]
    fn manifests() {
        let req = "# deps\nopenai==1.2.3\nrequests\nlangchain-openai>=0.1\nsentence-transformers\n";
        let got = names(
            TextKind::PyManifest(PyManifest::Requirements),
            "requirements.txt",
            req,
        );
        assert_eq!(got.len(), 3, "{got:?}");
        let pj = "[project]\nname = \"app\"\ndependencies = [\n  \"anthropic>=0.30\",\n  \"httpx\",\n]\n";
        assert_eq!(
            names(
                TextKind::PyManifest(PyManifest::Pyproject),
                "pyproject.toml",
                pj
            )
            .len(),
            1
        );
        let pkg = "{\n \"dependencies\": {\n  \"openai\": \"^4.0.0\",\n  \"express\": \"^4\",\n  \"@ai-sdk/openai\": \"1.0.0\"\n }\n}";
        assert_eq!(names(TextKind::PackageJson, "package.json", pkg).len(), 2);
        let gm = "module x\n\nrequire (\n\tgithub.com/ollama/ollama v0.3.0\n)\n";
        assert_eq!(names(TextKind::GoMod, "go.mod", gm).len(), 1);
    }

    #[test]
    fn env_names_only_never_values() {
        let t = "OPENAI_API_KEY=sk-secretvalue12345678901234\nDEBUG=1\n";
        let hits = scan_text(TextKind::Config, ".env", t);
        assert_eq!(hits.len(), 1);
        assert_eq!(hits[0].evidence, "OPENAI_API_KEY");
        assert!(!hits[0].evidence.contains("sk-"));
    }

    #[test]
    fn hosted_model_ids() {
        let t = "client.create(model=\"gpt-4o\", x=1)\nm = {\"model\": \"claude-3-5-sonnet-latest\"}\nmodel = \"my-local-thing\"\nmodel_name: o3-mini\nmodel_id = \"anthropic.claude-3-haiku\"\n";
        let got = names(TextKind::Python, "a.py", t);
        assert!(got.contains(&("openai".into(), "gpt-4o".into(), Asset::Model)));
        assert!(got.contains(&(
            "anthropic".into(),
            "claude-3-5-sonnet-latest".into(),
            Asset::Model
        )));
        assert!(got.contains(&(
            "anthropic".into(),
            "anthropic.claude-3-haiku".into(),
            Asset::Model
        )));
        assert!(!got.iter().any(|g| g.1 == "my-local-thing"));
        assert_eq!(model_provider("o3-mini"), Some("openai"));
        assert_eq!(model_provider("o2"), None);
    }

    #[test]
    fn aiinv_signatures_are_covered() {
        let t = "agent = create_react_agent(llm, tools)\ng = StateGraph(S)\n@tool\ndef f(): pass\nmcp = FastMCP(\"notes\")\nc = chromadb.PersistentClient(path='x')\np = Pinecone(api_key=k)\n";
        let got = names(TextKind::Python, "a.py", t);
        for want in [
            ("langchain", "langchain-agent", Asset::Agent),
            ("langgraph", "langgraph-agent", Asset::Agent),
            ("langchain", "langchain-tool", Asset::Tool),
            ("mcp", "notes", Asset::McpServer),
            ("chroma", "chroma", Asset::VectorStore),
            ("pinecone", "pinecone", Asset::VectorStore),
        ] {
            assert!(
                got.contains(&(want.0.into(), want.1.into(), want.2)),
                "{want:?} in {got:?}"
            );
        }
    }

    #[test]
    fn model_file_names() {
        assert_eq!(model_file_name("models/a.GGUF").as_deref(), Some("a.GGUF"));
        assert_eq!(
            model_file_name("w/pytorch_model-00001.bin").as_deref(),
            Some("pytorch_model-00001.bin")
        );
        assert_eq!(model_file_name("w/data.bin"), None);
        assert_eq!(model_file_name("README.md"), None);
    }
}
