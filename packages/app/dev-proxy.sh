#!/usr/bin/env bash
# Run the app dev server against the installed bellud service (password protected) on 127.0.0.1:4096.
# Vite proxies /api and /auth to bellud and adds the password server-side; the browser only talks to :4444.
set -euo pipefail
cd "$(dirname "$0")"
set -a
. "$HOME/.config/bellucode/env"
set +a
export BELLUCODE_DEV_PROXY="${BELLUCODE_DEV_PROXY:-http://127.0.0.1:4096}"
export VITE_BELLUCODE_SERVER_PORT=4444
# The browser calls the page's own origin, which Vite proxies to bellud, so any forwarded URL works.
export VITE_BELLUCODE_SERVER_MODE=origin
exec bun dev -- --port 4444
