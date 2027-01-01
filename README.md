<p align="center">
  <a href="https://code.belluai.com">
    <picture>
      <source srcset="docs/assets/logo-dark.svg" media="(prefers-color-scheme: dark)">
      <source srcset="docs/assets/logo-light.svg" media="(prefers-color-scheme: light)">
      <img src="docs/assets/logo-light.svg" alt="Bellu Code logo" width="320">
    </picture>
  </a>
</p>
<h1 align="center">Bellu Code: the security-first, open-source AI coding agent</h1>
<p align="center">Write code with an AI agent that checks it against known vulnerabilities as you work.</p>
<p align="center">
  <a href="https://github.com/dhana0123/bellu-code/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/dhana0123/bellu-code?style=flat-square" /></a>
  <a href="https://github.com/dhana0123/bellu-code/actions/workflows/ci.yml"><img alt="Build status" src="https://img.shields.io/github/actions/workflow/status/dhana0123/bellu-code/ci.yml?style=flat-square&label=build" /></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/dhana0123/bellu-code?style=flat-square" /></a>
  <a href="https://github.com/dhana0123/bellu-code/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/dhana0123/bellu-code?style=flat-square" /></a>
</p>
<p align="center">
  <a href="https://code.belluai.com">Website</a> ·
  <a href="https://code.belluai.com/changelog">Changelog</a> ·
  <a href="https://code.belluai.com/contact">Contact</a> ·
  <a href="https://github.com/dhana0123/bellu-code/issues">Report a bug</a>
</p>

[![Bellu Code: try the live demo](docs/assets/bellu-code-demo.png)](https://code.belluai.com/demo)
<p align="center"><a href="https://code.belluai.com/demo"><b>Try the live demo</b></a></p>

---

Bellu Code is an open-source AI coding agent for your terminal and desktop. It does more than generate code. It
connects to the Bellu Security Knowledge Graph, a database of CVEs, vulnerable packages and known attacks, so the
agent can look up known vulnerabilities before it writes or reviews security-sensitive code.

Use it to understand a codebase, find vulnerable dependencies, scan for secrets and weaknesses, and generate fixes,
with the model provider of your choice.

> [!NOTE]
> Bellu Code is in alpha. Expect some bugs while we fix things actively. Please [report a bug](https://github.com/dhana0123/bellu-code/issues) if you hit one.

## Why Bellu Code

- **Security-first.** The agent checks code and dependencies against known CVEs while it works, not in a separate step afterwards.
- **Open source.** The full agent, desktop app, terminal UI and scanner are in this repository under the MIT license.
- **Bring your own model.** Works with Anthropic, OpenAI, Google, Azure OpenAI, Amazon Bedrock, GitHub Copilot, xAI, OpenRouter and local models.
- **Desktop app and terminal UI.** Use the same agent from a desktop app for Windows, macOS and Linux, or from your terminal.
- **Built for real projects.** Sessions are saved per project, and settings live in plain JSON files you can commit.

## Installation

```bash
# macOS and Linux
curl -fsSL https://code.belluai.com/install | bash

# Windows (PowerShell)
irm https://code.belluai.com/install.ps1 | iex

# Node.js 18 or later
npm install -g @belluai/cli
bun install -g @belluai/cli
```

The install scripts install nothing unless the downloaded archive matches the checksum in `SHA256SUMS`. They put the
`bellu` command in `~/.bellu/bin`. Set `BELLU_INSTALL_DIR` to use another folder, or `BELLU_VERSION` to pin a version.

### Desktop app

Download the desktop app from the [latest release](https://github.com/dhana0123/bellu-code/releases/latest).

| Platform | Download |
| --- | --- |
| Windows (64-bit) | `bellu-code-windows-x64.exe` |
| macOS, Apple silicon | `bellu-code-mac-arm64.dmg` |
| macOS, Intel | `bellu-code-mac-x64.dmg` |
| Linux x64 | `bellu-code-linux-x64.AppImage` or `.deb` |
| Linux ARM64 | `bellu-code-linux-arm64.AppImage` or `.deb` |

The installers are not signed yet, so Windows and macOS warn you the first time you open the app.
[docs/install.md](docs/install.md) shows how to open it and how updates work. Check any download against
`SHA256SUMS-desktop` in the same release.

## Agents

Bellu Code ships with built-in agents. Pick one in a session, or let the default agent call the others.

| Agent | What it does |
| --- | --- |
| `explore` | Fast codebase exploration. Finds files by pattern, searches code for keywords, and answers questions about how the code works. |
| `general` | General-purpose agent for complex research and multi-step tasks. It can run several units of work in parallel. |
| `seek` | Looks up known CVEs and fix commits for weaknesses a task might introduce. Use it before writing or reviewing security-sensitive code. |
| `translator` | Translates content into a given language while keeping technical terms intact. |

## What you can do

- **Understand your code.** Ask questions about a large codebase and get answers grounded in your files.
- **Find vulnerable dependencies.** Build a software bill of materials (BOM) and match packages against known CVEs and supply-chain risks.
- **Detect weaknesses and secrets.** Scan for exposed secrets, infrastructure-as-code misconfigurations and code vulnerabilities from the Scanners and Findings pages in the app.
- **Prioritize risk.** Link findings to global vulnerability and threat intelligence to see which ones matter most.
- **Fix with AI.** Generate fixes for security issues and check that they hold.

## More about Bellu
### Bellu Scan
[bellu-scan](bellu-scan) is a fast, local code security scanner written in Rust. You point it at a folder and get one
report. It powers the Scanners and Findings pages in the app.
| Feature | What it does |
| --- | --- |
| Secrets | Finds exposed API keys and tokens, including encoded ones, and can scan git history. Reports show only a redacted value, never the secret. Optional live checks tell you whether a key is still active. |
| Dependencies (SBOM) | Reads lockfiles and manifests for npm, pnpm, yarn, pip, Poetry, Go, Cargo, Maven, Gradle, Composer, Bundler, NuGet and more. Exports CycloneDX and SPDX. |
| Known vulnerabilities | Matches packages against the Bellu Security Knowledge Graph, with OSV as a fallback. Only package identifiers are sent, never your code. Severity uses CVSS, and CISA KEV packages are raised to at least high. |
| Infrastructure as code | Checks Dockerfile, Kubernetes, Terraform, CloudFormation, Helm and Kustomize. Rules map to CIS, NIST 800-53, PCI-DSS and SOC 2, with a pass or fail view per control. |
| Code vulnerabilities (SAST) | Tracks untrusted input to dangerous calls, including across files. Covers JS/TS, Python, Go, Java, PHP, Ruby, C#, Kotlin, Rust, C and C++, with models for Express, Django, Flask, FastAPI, Spring, Rails and ASP.NET. |
| Cryptography | Flags weak algorithms and key sizes, and lists what needs to change for post-quantum readiness. |
| AI usage | Finds AI SDK and model use, prompt-injection risks, risky MCP and agent settings, and unsafe model files. |
| Licenses | Reports the licenses of your dependencies. |
| CI and daily use | Scan only changed or staged files, set a baseline, suppress findings inline, and fail a build at the severity you choose. Output is JSON, SARIF or table. |
### Bellu Security Knowledge Graph
The [Bellu Security Knowledge Graph](https://code.belluai.com/security-intelligence-graph) (BSKG) is a graph of
vulnerability intelligence. It links weaknesses, CVEs, advisories, affected packages, fix commits, exploits and
attacks, so one lookup answers "is this affected, how is it attacked, and how do I fix it".
| Feature | What it does |
| --- | --- |
| Many sources, one graph | Combines MITRE CWE, NVD, OSV, GitHub advisories, CISA KEV, EPSS and Exploit-DB metadata. CAPEC, ATT&CK and ATLAS links are planned. |
| Risk signals | Each vulnerability carries CVSS, EPSS exploit likelihood and KEV status, so you can fix what matters first. |
| Fix guidance | Advisories point to fixed versions and fix commits. |
| Used by the agent | The `seek` agent queries it before you write or review security-sensitive code. |
| Used by the scanner | Findings from bellu-scan link to the advisories and threat intelligence behind them. |
| REST API | Look up advisories in batches with an API key. You can also self-host it. |
### Coming soon
- **Cloud sources and attack paths.** Connect cloud accounts, map how resources relate, and trace the paths an attacker could follow between them.
- **Offensive AI agents.** Agents that test your own systems the way an attacker would.
- **Unified knowledge graph.** One graph that joins code, dependencies, cloud resources and threat intelligence.
These features are not available yet, and the details may change before release.
## Configuration

Bellu reads settings from `~/.config/bellu/bellu.json`, from `bellu.json` or `.bellu/bellu.json` in your project, and
from `BELLU_*` environment variables. Later sources override earlier ones. See [docs/config.md](docs/config.md) for
every key and variable.

Related guides: [agent runtime](docs/agent-runtime.md), [hooks](docs/hooks.md), [plugins](docs/plugins.md) and
[terminal keybindings](docs/tui-keybindings.md).

## Build from source

This is a single Go module (`github.com/dhana0123/bellu-code`) with a Rust scanner workspace and a pnpm web workspace.

```bash
go build -trimpath -o dist/bellu ./cmd/bellu
```

See [docs/build.md](docs/build.md) for external dependencies and the full build.

## Related projects

- [Bellu Intel](https://intel.belluai.com): the vulnerability intelligence console and API behind the security knowledge graph.
- [Bellu Security Knowledge Graph](https://code.belluai.com/security-intelligence-graph): an open graph of CVEs, packages and attacks.
- [bellu-scan](bellu-scan): a local code security scanner written in Rust, in early development.

## Contributing

Pull requests are welcome. To report a bug, [open an issue](https://github.com/dhana0123/bellu-code/issues). To fix
one, [open a pull request](https://github.com/dhana0123/bellu-code/pulls). See [code.belluai.com/contribute](https://code.belluai.com/contribute) for how to get started.

## FAQ

**What is Bellu Code?**
An open-source AI coding agent that checks code and dependencies against a security knowledge graph while it works.

**How is it different from other AI coding agents?**
Security checks are part of the agent loop. The `seek` agent looks up CVEs and fix commits, and the scanner finds
vulnerable dependencies, secrets and weaknesses in the project you are working on.

**Which models does it support?**
Anthropic, OpenAI, Google, Azure OpenAI, Amazon Bedrock, GitHub Copilot, xAI, OpenRouter and local models.

**Is it free?**
Yes. Bellu Code is free and open source under the MIT license. Hosted services such as Bellu Intel have their own
[pricing](https://code.belluai.com/pricing).

## License

Copyright (c) 2025 Bellu Technologies Pvt Ltd. Released under the MIT License; see [LICENSE](LICENSE).

---

**Keywords:** open-source AI coding agent, secure code generation, AI code security, vulnerability scanner, CVE
lookup, dependency scanning, software bill of materials, SAST, secrets detection, security knowledge graph, terminal
AI agent, desktop AI coding assistant.

**Community** [GitHub](https://github.com/dhana0123/bellu-code) | [Website](https://code.belluai.com) | [Contact us](https://code.belluai.com/contact)
