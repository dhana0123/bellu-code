/**
 * WebSocket address of a session's terminal. `origin` is the page's location (protocol and host); the route lives on
 * the same server as the rest of the API.
 */
export function terminalUrl(origin: { protocol: string; host: string }, sessionId: string, cols: number, rows: number): string {
  const scheme = origin.protocol === "https:" ? "wss" : "ws";
  const q = new URLSearchParams({ cols: String(cols), rows: String(rows) });
  return `${scheme}://${origin.host}/api/session/${encodeURIComponent(sessionId)}/terminal?${q}`;
}

/**
 * Opens a shell in the session's folder. Binary frames sent are keystrokes, binary frames received are output, and a
 * text frame `{"type":"resize","cols","rows"}` resizes the terminal. The shell ends when the socket closes.
 */
export function openTerminal(sessionId: string, size: { cols: number; rows: number }, origin = globalThis.location): WebSocket {
  const ws = new WebSocket(terminalUrl(origin, sessionId, size.cols, size.rows));
  ws.binaryType = "arraybuffer";
  return ws;
}

/** The control frame that tells the server the terminal's new size. */
export const terminalResize = (cols: number, rows: number) => JSON.stringify({ type: "resize", cols, rows });
