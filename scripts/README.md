# scripts

## smoke-model-layer.sh

Manual live check of the adaptive model layer. It builds `bellu`, starts `bellu serve` on a free loopback port with a temporary HOME and project, sends "List the files here, then read one and summarize it in one sentence" to each model whose API key is set, and prints one row per model:

- REASON-OFF: whether a `notice` part with kind `reasoning_off` was stored.
- TOOLS: number of tool parts.
- TEXT-BETWEEN: whether a text part sits between two tool parts of the turn.
- FINISH tool_calls: count of stored `finish` parts with reason `tool_calls`. They are hidden in the UI by `web/packages/app/src/session/logic/rows.ts`.

A model passes when it made tool calls, wrote text between them and stored tool_calls finish parts. Exit 0 when all checked models pass, 1 otherwise. With no keys set it prints `skipped: no API keys` and exits 0. Key values are never printed.

```sh
scripts/smoke-model-layer.sh
MODELS="anthropic/claude-sonnet-4-6 openai/gpt-5" EFFORT=high scripts/smoke-model-layer.sh
```

Keys read: `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY` or `GOOGLE_GENERATIVE_AI_API_KEY`, `DEEPSEEK_API_KEY`, `GROQ_API_KEY`. Other variables: `EFFORT` (default medium), `TIMEOUT` seconds per turn (default 180). Requires `go`, `curl`, `jq`.
