import type { SessionFile } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { createEffect, createResource, For, type JSX, Match, Show, Switch } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { highlight } from "./markdown/highlight";

/** Seam for syntax highlighting: maps one line of text to rendered content. Plain text when absent. */
export type LineHighlighter = (line: string, path: string) => JSX.Element;

/** Fence language for a path: the extension (`Makefile`-style names have none and stay plain). */
export function langFromPath(path: string): string | undefined {
  const name = path.split("/").pop() ?? "";
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1) : undefined;
}
/** Splits Shiki's output into the inner HTML of each line, or null when it does not match `count` lines. */
export function splitHighlighted(html: string, count: number): string[] | null {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const lines = Array.from(doc.querySelectorAll("code > .line"), (l) => l.innerHTML);
  return lines.length === count ? lines : null;
}
const NOTE = "px-3 py-4 text-[13px] text-muted-foreground";

function statusOf(error: unknown): number | undefined {
  return typeof error === "object" && error !== null && "status" in error ? Number((error as { status: unknown }).status) : undefined;
}

type Loaded = { kind: "ok"; file: SessionFile } | { kind: "missing" } | { kind: "error"; message: string };

/** A text file of the session's workspace as numbered lines; `line` is scrolled into view and marked. */
export function FileViewer(props: { sessionId: string; path: string; line?: number | null; highlight?: LineHighlighter }) {
  const client = useClient();
  const [loaded] = createResource(
    () => ({ id: props.sessionId, path: props.path }),
    async (src): Promise<Loaded> => {
      try {
        return { kind: "ok", file: await client.session.file(src.id, { path: src.path }) };
      } catch (e) {
        return statusOf(e) === 404 ? { kind: "missing" } : { kind: "error", message: describeError(e) };
      }
    },
  );
  // Highlighting runs once per loaded file; until it resolves (or when unsupported) lines are plain text.
  const [marked] = createResource(
    () => {
      const r = loaded();
      const lang = langFromPath(props.path);
      return r && r.kind === "ok" && !r.file.binary && lang && !props.highlight ? { content: r.file.content, lang } : null;
    },
    async (src) => {
      const html = await highlight(src.content, src.lang);
      return html ? splitHighlighted(html, src.content.split("\n").length) : null;
    },
  );
  let box: HTMLDivElement | undefined;
  const lines = (file: SessionFile) => file.content.split("\n");
  createEffect(() => {
    const result = loaded();
    const target = props.line;
    if (!result || result.kind !== "ok" || !target) return;
    queueMicrotask(() => box?.querySelector<HTMLElement>(`[data-line="${target}"]`)?.scrollIntoView?.({ block: "center" }));
  });
  return (
    <div data-file-viewer class="flex min-h-0 flex-1 flex-col">
      <Show when={loaded()} fallback={<p class={NOTE}>Loading…</p>}>
        {(result) => (
          <Switch>
            <Match when={result().kind === "missing"}>
              <p data-file-missing class={NOTE}>File not found</p>
            </Match>
            <Match when={result().kind === "error"}>
              <p data-file-error role="alert" class={NOTE}>{(result() as { message: string }).message}</p>
            </Match>
            <Match when={result().kind === "ok" && (result() as { file: SessionFile }).file.binary}>
              <p data-file-binary class={NOTE}>Binary file</p>
            </Match>
            <Match when={result().kind === "ok" && (result() as { file: SessionFile }).file}>
              {(() => {
                const file = () => (result() as { file: SessionFile }).file;
                return (
                  <>
                    <p class="truncate px-3 py-1 font-mono text-[12px] leading-5 text-muted-foreground">{props.path}</p>
                    <Show when={file().truncated}>
                      <p data-file-truncated class="px-3 pb-1 text-[12px] leading-4 text-muted-foreground">
                        This file is large, so only the first part is shown.
                      </p>
                    </Show>
                    <div ref={box} class="min-h-0 flex-1 overflow-auto py-1 font-mono text-[12px] leading-5">
                      <For each={lines(file())}>
                        {(text, i) => (
                          <div
                            data-line={i() + 1}
                            data-marked={props.line === i() + 1 ? "" : undefined}
                            class={cn("flex min-w-max", props.line === i() + 1 && "bg-hover")}
                          >
                            <span class="w-12 shrink-0 select-none pe-3 text-end text-muted-foreground">{i() + 1}</span>
                            <Show
                              when={marked.latest?.[i()]}
                              fallback={<span class="whitespace-pre text-foreground">{props.highlight ? props.highlight(text, props.path) : text}</span>}
                            >
                              {(h) => <span class="whitespace-pre text-foreground" data-highlighted innerHTML={h()} />}
                            </Show>
                          </div>
                        )}
                      </For>
                    </div>
                  </>
                );
              })()}
            </Match>
          </Switch>
        )}
      </Show>
    </div>
  );
}
