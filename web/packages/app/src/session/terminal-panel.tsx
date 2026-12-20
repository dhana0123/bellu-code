import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { RotateCw } from "lucide-solid";
import { createSignal, onCleanup, onMount, Show } from "solid-js";
import { openTerminal, terminalResize } from "@bellucode/client";
import { terminalTheme } from "./logic/terminal";

type Status = "connecting" | "open" | "closed";

const readToken = (name: string) =>
  typeof document === "undefined" ? "" : getComputedStyle(document.documentElement).getPropertyValue(name);

/**
 * A shell in the session's folder, in the dock. Keystrokes go to the server as binary WebSocket frames and output comes
 * back the same way; the terminal follows the panel's size. The shell ends when the panel closes; Restart opens a new one.
 */
export function TerminalPanel(props: { sessionId: string }) {
  let host: HTMLDivElement | undefined;
  const [status, setStatus] = createSignal<Status>("connecting");
  let term: Terminal | undefined;
  let fit: FitAddon | undefined;
  let socket: WebSocket | undefined;
  const encoder = new TextEncoder();

  const connect = () => {
    if (!term || !fit) return;
    socket?.close();
    term.reset();
    setStatus("connecting");
    const ws = openTerminal(props.sessionId, { cols: term.cols, rows: term.rows });
    socket = ws;
    ws.onopen = () => {
      if (socket !== ws) return;
      setStatus("open");
      term?.focus();
    };
    ws.onmessage = (e) => {
      if (socket !== ws) return;
      term?.write(typeof e.data === "string" ? e.data : new Uint8Array(e.data as ArrayBuffer));
    };
    ws.onclose = () => {
      if (socket !== ws) return;
      setStatus("closed");
      term?.write("\r\n\x1b[2m[shell ended]\x1b[0m\r\n");
    };
  };

  onMount(() => {
    if (!host) return;
    term = new Terminal({
      cursorBlink: true,
      fontSize: 12,
      fontFamily: readToken("--font-mono").trim() || "ui-monospace, SFMono-Regular, Menlo, monospace",
      theme: terminalTheme(readToken),
      scrollback: 5000,
      allowProposedApi: false,
    });
    fit = new FitAddon();
    term.loadAddon(fit);
    term.open(host);
    fit.fit();
    term.onData((data) => {
      if (socket && socket.readyState === socket.OPEN) socket.send(encoder.encode(data));
    });
    term.onResize(({ cols, rows }) => {
      if (socket && socket.readyState === socket.OPEN) socket.send(terminalResize(cols, rows));
    });
    const observer = new ResizeObserver(() => {
      try {
        fit?.fit();
      } catch {
        // The panel is hidden or has no size yet.
      }
    });
    observer.observe(host);
    connect();
    onCleanup(() => {
      observer.disconnect();
      const ws = socket;
      socket = undefined;
      ws?.close();
      term?.dispose();
    });
  });

  return (
    <div data-component="terminal-panel" class="relative flex min-h-0 flex-1 flex-col bg-background">
      <div class="flex h-8 shrink-0 items-center gap-2 border-b border-hairline px-3 text-[12px] leading-4 text-muted-foreground">
        <span
          aria-hidden="true"
          class={status() === "open" ? "size-1.5 rounded-full bg-success" : status() === "connecting" ? "size-1.5 rounded-full bg-warning" : "size-1.5 rounded-full bg-fg-faint"}
        />
        <span data-terminal-status class="flex-1">
          {status() === "open" ? "Shell running" : status() === "connecting" ? "Starting shell…" : "Shell ended"}
        </span>
        <Show when={status() === "closed"}>
          <button
            type="button"
            data-terminal-restart
            onClick={connect}
            class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[12px] text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <RotateCw size={12} /> Restart
          </button>
        </Show>
      </div>
      <div ref={host} data-terminal class="min-h-0 flex-1 overflow-hidden px-2 py-1" />
    </div>
  );
}
