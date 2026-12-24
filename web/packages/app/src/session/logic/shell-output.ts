// Background shell output polling, ported from OpenCode's ShellDisplay `loadBackgroundOutput`.
// A pure reducer plus a Solid hook. The fetch function is injected by the caller.
import { createEffect, createMemo, createSignal, onCleanup, type Accessor } from "solid-js";
import { stripAnsi } from "./ansi";
import { SHELL_DISPLAY_LIMIT } from "./shell-display";

export interface ShellOutputState {
  text: string;
  cursor: number;
  omitted: boolean;
  done: boolean;
}

export interface ShellOutputPage {
  output: string;
  cursor: number;
  size: number;
  truncated: boolean;
}

export const EMPTY_OUTPUT: ShellOutputState = { text: "", cursor: 0, omitted: false, done: false };

export const SHELL_POLL_INTERVAL = 1000;

/**
 * Append a page, keep the last `limit` characters, and mark `omitted` when the page was
 * truncated after offset 0 or text was trimmed from the front. `start` is the cursor the
 * page was requested with.
 */
export function mergeShellOutput(
  state: ShellOutputState,
  page: ShellOutputPage,
  start: number,
  exited: boolean,
  limit: number = SHELL_DISPLAY_LIMIT,
): ShellOutputState {
  let text = stripAnsi(state.text + page.output);
  let omitted = state.omitted || (page.truncated && start > 0);
  if (text.length > limit) {
    text = limit > 0 ? text.slice(text.length - limit) : "";
    omitted = true;
  }
  return {
    text,
    cursor: page.cursor,
    omitted,
    done: state.done || (exited && page.cursor >= page.size),
  };
}

/** Text to show: "[earlier output omitted]\n" precedes the text when output was dropped. */
export function displayOutput(state: ShellOutputState): string {
  return state.omitted ? `[earlier output omitted]\n${state.text}` : state.text;
}

export function createShellOutput(args: {
  id: () => string | undefined;
  running: () => boolean;
  active: () => boolean;
  fetch: (id: string, cursor: number) => Promise<ShellOutputPage>;
  interval?: number;
}): { state: Accessor<ShellOutputState> } {
  const [state, setState] = createSignal<ShellOutputState>(EMPTY_OUTPUT);
  const interval = args.interval ?? SHELL_POLL_INTERVAL;
  let current = EMPTY_OUTPUT;
  let busy = false;
  let disposed = false;
  let sawRunning = false;
  let currentId: string | undefined;

  const apply = (next: ShellOutputState) => {
    current = next;
    setState(next);
  };

  // One request per call; after exit, keep requesting until done or no progress.
  const poll = async () => {
    if (disposed || busy) return;
    const id = args.id();
    if (!id) return;
    busy = true;
    try {
      do {
        const start = current.cursor;
        let page: ShellOutputPage | undefined;
        try {
          page = await args.fetch(id, start);
        } catch {
          page = undefined;
        }
        if (disposed || !page) return;
        const exited = !args.running();
        apply(mergeShellOutput(current, page, start, exited));
        if (!exited || current.done || current.cursor <= start) return;
      } while (true);
    } finally {
      busy = false;
    }
  };

  const done = createMemo(() => state().done);

  createEffect(() => {
    const id = args.id();
    const running = args.running();
    const active = args.active();
    if (id !== currentId) {
      currentId = id;
      sawRunning = false;
      apply(EMPTY_OUTPUT);
    }
    if (running) sawRunning = true;
    // After exit, drain once when the shell was seen running or when the card is shown
    // (a card mounted after the shell exited loads its output on expand).
    const polling = Boolean(id) && !done() && (running ? active : sawRunning || active);
    if (!polling) return;
    void poll();
    const timer = setInterval(() => void poll(), interval);
    onCleanup(() => clearInterval(timer));
  });

  onCleanup(() => {
    disposed = true;
  });

  return { state };
}
