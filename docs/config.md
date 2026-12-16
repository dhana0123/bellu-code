# Configuration

Bellu reads its settings from several sources. When two sources set the same key, the later one in this list wins.

1. Built-in defaults.
2. Global files in `~/.config/bellu/`: `bellu.json`, then `bellu.jsonc`. If both exist, `bellu.jsonc` wins.
3. Project files: `<project>/bellu.json` and `<project>/bellu.jsonc`, then `<project>/.bellu/bellu.json` and `<project>/.bellu/bellu.jsonc`.
4. `BELLU_*` environment variables.
5. `BELLU_CONFIG_CONTENT`, an inline JSONC document. It is applied last.

A missing file is skipped. Files may contain comments and trailing commas.

## How values combine

- Objects merge key by key. A project file that sets only `server.port` keeps the global `server.hostname`.
- Scalars (strings, numbers, booleans) from a later source replace earlier values.
- Arrays replace the earlier array. They are not concatenated.
- A permission rule for one tool is replaced as a whole, because the order of its patterns matters.

## Environment variables

Each variable is parsed as the type of its key: integers, booleans (`true`/`false`), durations (`30s`, `1h`) and JSON for objects and arrays. Empty variables are ignored. A bad value stops startup with an error that names the variable, for example `BELLU_PORT: server.port: "abc" is not an integer`.

| Variable | Key |
|---|---|
| `BELLU_MODEL`, `BELLU_SMALL_MODEL`, `BELLU_DEFAULT_AGENT`, `BELLU_UPDATE` | `model`, `small_model`, `default_agent`, `update` |
| `BELLU_PERMISSIONS`, `BELLU_SKILLS`, `BELLU_INSTRUCTIONS` | `permissions`, `skills`, `instructions` (JSON) |
| `BELLU_COMPACTION_AUTO` | `compaction.auto` |
| `BELLU_HOSTNAME`, `BELLU_PORT`, `BELLU_PASSWORD`, `BELLU_CORS` | `server.*` |
| `BELLU_INFERENCE_URL`, `BELLU_CATALOG_URL`, `BELLU_UPDATE_URL`, `BELLU_INSTALL_URL`, `BELLU_RELEASE_URL`, `BELLU_CONSOLE_URL`, `BELLU_ACCOUNT_URL` | `endpoints.*` |
| `BELLU_STREAM_IDLE_TIMEOUT_S`, `BELLU_MAX_RETRIES` | `runtime.*` |
| `BELLU_PATHS_ALLOWED` | `paths.allowed` (JSON array) |
| `BELLU_BELLU_SCAN_PATH`, `BELLU_SCAN_JOB_TIMEOUT` | `scanner.bellu_scan_path`, `scanner.job_timeout` |
| `BELLU_BSKG_URL`, `BELLU_BSKG_KEY`, `BELLU_BSKG_TTL_HOURS`, `BELLU_BSKG_BATCH_SIZE`, `BELLU_BSKG_REQUESTS_PER_MINUTE`, `BELLU_BSKG_BACKOFF_INITIAL`, `BELLU_BSKG_BACKOFF_MAX` | `bskg.*` |
| `BELLU_CONFIG_CONTENT` | the whole document |

`BELLU_GRAPH_*` variables are not config keys. They are read directly by the graph engine.

Copied code that reads these names through `Resolved.Getenv` gets the final merged value, whichever source set it.
