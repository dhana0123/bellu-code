import { cn } from "@bellucode/ui";
import { createEffect, createMemo, createResource, For, on, Show, type JSX } from "solid-js";
import { getHighlightClient } from "./markdown/highlight-client";

/** Seam for syntax highlighting: maps one line of text to rendered content. Plain text when absent. */
export type LineHighlighter = (line: string, path: string) => JSX.Element;

/** File names whose language is not in an extension. */
const NAMED: Record<string, string> = {
  dockerfile: "docker",
  containerfile: "docker",
  makefile: "make",
  gnumakefile: "make",
  gemfile: "ruby",
  rakefile: "ruby",
  vagrantfile: "ruby",
};

/**
 * Fence language for a path: the extension, or the name itself for `Dockerfile`, `Makefile` and the like, and
 * `env` for `.env` files (`.env`, `.env.local`). Unknown names have none and stay plain.
 */
export function langFromPath(path: string): string | undefined {
  const name = path.split(/[\\/]/).pop() ?? "";
  const lower = name.toLowerCase();
  if (NAMED[lower]) return NAMED[lower];
  if (lower.startsWith("dockerfile.") || lower.endsWith(".dockerfile")) return "docker";
  if (lower === ".env" || lower.startsWith(".env.")) return "env";
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1) : undefined;
}

/** Splits Shiki's output into the inner HTML of each line, or null when it does not match `count` lines. */
export function splitHighlighted(html: string, count: number): string[] | null {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const lines = Array.from(doc.querySelectorAll("code > .line"), (l) => l.innerHTML);
  return lines.length === count ? lines : null;
}

/** Longest line, in characters, that still counts as already formatted. */
const LONG_LINE = 200;

/**
 * Minified JSON laid out with two-space indents, or null when the file is not JSON, is already spread over lines,
 * or does not parse. Only a file of at most two lines with a long line counts as minified.
 */
export function prettyJson(path: string, lines: readonly string[]): string[] | null {
  const lang = langFromPath(path)?.toLowerCase();
  if (lang !== "json" && lang !== "jsonc" && lang !== "json5") return null;
  if (lines.length === 0 || lines.length > 2 || !lines.some((l) => l.length > LONG_LINE)) return null;
  try {
    return JSON.stringify(JSON.parse(lines.join("\n")), null, 2).split("\n");
  } catch {
    return null;
  }
}

/** Lines `start`..`end` (1-based, inclusive) to mark; `end` defaults to `start`. */
export interface LineMark {
  start: number;
  end?: number;
}

/**
 * Numbered, syntax-highlighted lines of a file. The marked lines get the hover tint and the first one is scrolled
 * to the middle of the view once the lines are shown.
 */
export function CodeView(props: {
  path: string;
  lines: readonly string[];
  /** Number of the first line; 1 for a whole file. */
  firstLine?: number;
  mark?: LineMark | null;
  highlight?: LineHighlighter;
  class?: string;
  /** Shows the line number gutter; on by default. */
  lineNumbers?: boolean;
  /** Wraps long lines instead of scrolling sideways; off by default. */
  wrap?: boolean;
}) {
  // A minified JSON file (from line 1) is shown formatted; its line numbers are then the formatted ones, so the
  // mark is dropped.
  const pretty = createMemo(() => ((props.firstLine ?? 1) === 1 ? prettyJson(props.path, props.lines) : null));
  const lines = () => pretty() ?? props.lines;
  const first = () => props.firstLine ?? 1;
  const marked = (n: number) => {
    if (pretty()) return false;
    const m = props.mark;
    if (!m || m.start < 1) return false;
    return n >= m.start && n <= Math.max(m.start, m.end ?? m.start);
  };
  // Highlighting runs once per file; until it resolves (or when unsupported) lines are plain text.
  const [html] = createResource(
    () => {
      const lang = langFromPath(props.path);
      return lang && !props.highlight ? { content: lines().join("\n"), lang, count: lines().length } : null;
    },
    async (src) => {
      const out = await getHighlightClient().highlight(src.content, src.lang);
      return out ? splitHighlighted(out, src.count) : null;
    },
  );
  let box: HTMLDivElement | undefined;
  createEffect(
    on(
      () => [props.mark?.start, lines()] as const,
      ([target]) => {
        if (!target || pretty()) return;
        queueMicrotask(() => box?.querySelector<HTMLElement>(`[data-line="${target}"]`)?.scrollIntoView?.({ block: "center" }));
      },
    ),
  );
  return (
    <div ref={box} data-code-view class={cn("min-h-0 flex-1 overflow-auto py-1 font-mono text-[12px] leading-5", props.class)}>
      <Show when={pretty()}>
        <p data-code-formatted class="px-3 pb-1 font-sans text-[12px] leading-4 text-muted-foreground">
          Formatted for reading, so the line numbers are those of the formatted file.
        </p>
      </Show>
      <For each={lines()}>
        {(text, i) => {
          const n = () => first() + i();
          return (
            <div
              data-line={n()}
              data-marked={marked(n()) ? "" : undefined}
              class={cn("flex", props.wrap ? "min-w-0" : "min-w-max", props.lineNumbers === false && "ps-3", marked(n()) && "bg-hover")}
            >
              <Show when={props.lineNumbers !== false}>
                <span data-gutter class="w-12 shrink-0 select-none pe-3 text-end text-muted-foreground">{n()}</span>
              </Show>
              <Show
                when={html.latest?.[i()]}
                fallback={
                  <span class={cn("min-w-0 text-foreground", props.wrap ? "whitespace-pre-wrap break-all" : "whitespace-pre")}>
                    {props.highlight ? props.highlight(text, props.path) : text}
                  </span>
                }
              >
                {(h) => (
                  <span
                    class={cn("min-w-0 text-foreground", props.wrap ? "whitespace-pre-wrap break-all" : "whitespace-pre")}
                    data-highlighted
                    innerHTML={h()}
                  />
                )}
              </Show>
            </div>
          );
        }}
      </For>
    </div>
  );
}
