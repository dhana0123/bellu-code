#!/usr/bin/env bash
# Manual smoke test of the adaptive model layer (Req 12.7).
# For each model whose API key is set, runs a short tool-using prompt against a
# throwaway `bellu serve` and reports: reasoning-off notices, text between tool
# calls, and stored `finish` rows with reason tool_calls (hidden by rows.ts).
# Exit 0: every checked model passed, or no keys set ("skipped: no API keys").
# Exit 1: a checked model failed. Key values are never printed.
#
#   scripts/smoke-model-layer.sh
#   MODELS="anthropic/claude-sonnet-4-6 openai/gpt-5" EFFORT=high scripts/smoke-model-layer.sh
set -u

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EFFORT="${EFFORT:-medium}"
TIMEOUT="${TIMEOUT:-180}"
PROMPT="List the files here, then read one and summarize it in one sentence"
DEFAULT_MODELS="anthropic/claude-sonnet-4-6 anthropic/claude-sonnet-4-5 openai/gpt-5 google/gemini-2.5-flash google/gemini-3-pro-preview deepseek/deepseek-reasoner groq/openai/gpt-oss-20b"

for tool in curl jq go; do
  command -v "$tool" >/dev/null 2>&1 || { echo "missing required tool: $tool" >&2; exit 1; }
done

# has_key <provider>: true when an API key env var for the provider is set.
has_key() {
  case "$1" in
    anthropic) [ -n "${ANTHROPIC_API_KEY:-}" ] ;;
    openai)    [ -n "${OPENAI_API_KEY:-}" ] ;;
    google)    [ -n "${GEMINI_API_KEY:-}${GOOGLE_GENERATIVE_AI_API_KEY:-}" ] ;;
    deepseek)  [ -n "${DEEPSEEK_API_KEY:-}" ] ;;
    groq)      [ -n "${GROQ_API_KEY:-}" ] ;;
    *)         return 1 ;;
  esac
}

CHECK=()
for ref in ${MODELS:-$DEFAULT_MODELS}; do
  if has_key "${ref%%/*}"; then CHECK+=("$ref"); fi
done
if [ ${#CHECK[@]} -eq 0 ]; then
  echo "skipped: no API keys"
  exit 0
fi

WORK="$(mktemp -d)"
SERVER_PID=""
cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null && wait "$SERVER_PID" 2>/dev/null
  rm -rf "$WORK"
}
trap cleanup EXIT

mkdir -p "$WORK/project" "$WORK/home"
printf '# Demo\nA tiny project used by the smoke test.\n' >"$WORK/project/README.md"
printf 'package main\n\nfunc main() { println("hello") }\n' >"$WORK/project/main.go"
printf 'alpha\nbeta\ngamma\n' >"$WORK/project/notes.txt"

echo "building bellu..." >&2
(cd "$ROOT" && go build -o "$WORK/bellu" ./cmd/bellu) || { echo "build failed" >&2; exit 1; }

PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()' 2>/dev/null || echo $((20000 + RANDOM % 20000)))"
BASE="http://127.0.0.1:$PORT"
(cd "$WORK/project" && HOME="$WORK/home" XDG_DATA_HOME="$WORK/home/.local/share" XDG_CONFIG_HOME="$WORK/home/.config" \
  exec "$WORK/bellu" serve --hostname 127.0.0.1 --port "$PORT" >"$WORK/server.log" 2>&1) &
SERVER_PID=$!

for _ in $(seq 1 60); do
  curl -fs "$BASE/api/info" >/dev/null 2>&1 && break
  kill -0 "$SERVER_PID" 2>/dev/null || { echo "server exited early:" >&2; tail -5 "$WORK/server.log" >&2; exit 1; }
  sleep 0.5
done
curl -fs "$BASE/api/info" >/dev/null 2>&1 || { echo "server did not start" >&2; exit 1; }

# key_of <provider>: prints the key from the environment (never logged).
key_of() {
  case "$1" in
    anthropic) printf '%s' "${ANTHROPIC_API_KEY:-}" ;;
    openai)    printf '%s' "${OPENAI_API_KEY:-}" ;;
    google)    printf '%s' "${GEMINI_API_KEY:-${GOOGLE_GENERATIVE_AI_API_KEY:-}}" ;;
    deepseek)  printf '%s' "${DEEPSEEK_API_KEY:-}" ;;
    groq)      printf '%s' "${GROQ_API_KEY:-}" ;;
  esac
}

# store_key <provider>: hands the env key to the server (stdin, not argv).
store_key() {
  key_of "$1" | jq -Rs '{key: .}' |
    curl -s -o /dev/null -w '%{http_code}' -X PUT "$BASE/api/credential/$1" \
      -H 'Content-Type: application/json' --data-binary @- 2>/dev/null
}

# run_model <provider/model> -> prints one table row, returns 0 on pass.
run_model() {
  local ref="$1" prov="${1%%/*}" model="${1#*/}" sid body i busy
  store_key "$prov" >/dev/null
  sid="$(curl -fs -X POST "$BASE/api/session" -H 'Content-Type: application/json' \
    -d "$(jq -n --arg p "$prov" --arg m "$model" '{model:{provider_id:$p,model_id:$m}}')" | jq -r '.data.id // .id // empty')"
  [ -n "$sid" ] || { printf '%-44s %s\n' "$ref" "FAIL (session create)"; return 1; }

  body="$(jq -n --arg t "$PROMPT" --arg p "$prov" --arg m "$model" --arg e "$EFFORT" \
    '{text:$t,model:{provider_id:$p,model_id:$m},reasoning_effort:$e}')"
  curl -s -o "$WORK/prompt.json" -w "%{http_code}" -X POST "$BASE/api/session/$sid/prompt" -H "Content-Type: application/json" -d "$body" >"$WORK/code.txt"; grep -q "^202" "$WORK/code.txt" \
    || { printf '%-44s %s\n' "$ref" "FAIL (prompt rejected: $(jq -rc "(.error.message // .message // .error // .)" "$WORK/prompt.json" 2>/dev/null | cut -c1-80))"; return 1; }

  sleep 2
  for ((i = 0; i < TIMEOUT; i++)); do
    busy="$(curl -fs "$BASE/api/session/$sid" | jq -r '(.data // .).busy // false')"
    [ "$busy" = "false" ] && break
    sleep 1
  done
  [ "$busy" = "false" ] || { printf '%-44s %s\n' "$ref" "FAIL (timeout ${TIMEOUT}s)"; return 1; }

  # Parts of the assistant messages in order, flattened.
  curl -fs "$BASE/api/session/$sid/message" | jq -r '
    [ .data[] | select(.message.role=="assistant") | .parts[] ] as $p
    | ($p | map(select(.type=="notice" and .data.kind=="reasoning_off")) | length) as $notice
    | ($p | map(select(.type=="finish" and .data.reason=="tool_calls")) | length) as $fin
    | ($p | map(select(.type=="tool")) | length) as $tools
    | ($p | map(.type) | to_entries
        | (map(select(.value=="tool") | .key) ) as $t
        | if ($t|length)==0 then 0
          else [ .[] | select(.value=="text" and .key>($t|first) and .key<($t|last)) ] | length end) as $between
    | "\($notice) \($tools) \($between) \($fin)"' >"$WORK/out.txt" 2>/dev/null
  read -r notice tools between fin <"$WORK/out.txt"
  [ -n "${tools:-}" ] || { printf '%-44s %s\n' "$ref" "FAIL (no messages)"; return 1; }

  local verdict="ok" rc=0
  if [ "$tools" -eq 0 ]; then verdict="FAIL (no tool calls)"; rc=1
  elif [ "$between" -eq 0 ]; then verdict="FAIL (no text between tools)"; rc=1
  elif [ "$fin" -eq 0 ]; then verdict="FAIL (no tool_calls finish)"; rc=1; fi
  printf '%-44s %-8s %-6s %-14s %-14s %s\n' "$ref" "$([ "$notice" -gt 0 ] && echo yes || echo no)" "$tools" \
    "$([ "$between" -gt 0 ] && echo yes || echo no)" "$fin (hidden)" "$verdict"
  return $rc
}

printf '%-44s %-8s %-6s %-14s %-14s %s\n' MODEL "REASON-OFF" TOOLS "TEXT-BETWEEN" "FINISH tool_calls" RESULT
fail=0
for ref in "${CHECK[@]}"; do
  run_model "$ref" || fail=1
done
echo "note: finish rows with reason tool_calls are stored but hidden by web/packages/app/src/session/logic/rows.ts" >&2
exit $fail
