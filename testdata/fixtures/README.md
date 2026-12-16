# Parity fixtures

Data for the Parity_Suite (`tools/parity`). Everything here is committed data. Nothing reads a
reference tree at run time.

| Path | Content |
| --- | --- |
| `codegraph/repo/` | Small Python repository built into Bellu_Graph. |
| `codegraph/expected.json` | Files, symbols, communities and relations (kind and confidence) the build must produce. Entities are named `path` (file) and `path::qualified` (symbol). |
| `codegraph/finding.json` | Finding with file evidence at `util.py:6`. It must link to file `util.py` and symbol `helper`. |
| `bskg/packages.json`, `bskg/vulnerabilities.json` | Fixture packages (versionless purls) and the CVE records the test BSKG server returns. |
| `bskg/expected.json` | Package to CVE links, `source` and the allowed request log. |
| `seed/` | Seed data for `bellu serve`: one finding, one BOM component, one scanner. Paths in `seed/scanners.json` are relative to this directory's parent. |
| `provider/one-tool-call.json` | Script for the `fake` provider: one tool call, then a final answer. |

The code-graph expectations and the vulnerability records were recorded once from the reference
implementation on the same repository. Mapping applied to the recorded graph: `imports_from` is
`imports` (file to file), `method` is `contains`, `EXTRACTED` is `extracted`, `INFERRED` is
`inferred`. The reference file-to-imported-symbol `imports` edges and file members of communities
are not part of the Bellu model and are left out.
