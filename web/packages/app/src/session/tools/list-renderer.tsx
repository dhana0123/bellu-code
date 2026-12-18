import { For, Show } from "solid-js";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";

export type GrepFile = { path: string; matches: { line: number; text: string }[] };
export type ListResult = { paths: string[]; files: GrepFile[]; count: number };

const NOTE = /^\((Results are truncated|\[)/;

/** Splits tool output text into result entries. `grep` output is grouped by file with match lines. */
export function parseResult(tool: string, output: string, metadata?: Record<string, unknown>): ListResult {
  const lines = output.split("\n");
  let paths: string[] = [];
  const files: GrepFile[] = [];
  if (tool === "grep") {
    let cur: GrepFile | undefined;
    for (const l of lines) {
      const m = /^ {2}Line (\d+): (.*)$/.exec(l);
      if (m && cur) cur.matches.push({ line: Number(m[1]), text: m[2]! });
      else if (l.endsWith(":") && !l.startsWith(" ")) files.push((cur = { path: l.slice(0, -1), matches: [] }));
    }
  } else if (tool === "list") {
    paths = lines.slice(1).filter((l) => l && !NOTE.test(l));
  } else {
    paths = lines.filter((l) => l && !NOTE.test(l) && l !== "No files found");
  }
  const key = tool === "grep" ? "matches" : "count";
  const n = metadata?.[key];
  const count = typeof n === "number" && n >= 0 ? n : tool === "grep" ? files.reduce((a, f) => a + f.matches.length, 0) : paths.length;
  return { paths, files, count };
}

/** Renderer shared by `list`, `glob` and `grep`. */
export function ListRenderer(props: ToolRendererProps) {
  const input = () => parseInput(props.view.input);
  const str = (k: string) => {
    const v = input()?.[k];
    return typeof v === "string" ? v : "";
  };
  const target = () => (props.view.tool === "list" ? str("path") || "." : str("pattern"));
  const valid = () => (props.view.tool === "list" ? input() !== null && (input()!.path === undefined || typeof input()!.path === "string") : !!str("pattern"));
  const result = () => parseResult(props.view.tool, props.view.output ?? "", props.view.metadata);
  const done = () => props.view.status === "completed";
  return (
    <Show when={valid()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">{props.view.tool}</span>
            <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-list-target>{target()}</span>
            <Show when={props.view.tool !== "list" && str("path")}>
              <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-list-path>{str("path")}</span>
            </Show>
            <Show when={done()}>
              <span class="ml-auto shrink-0 text-xs text-muted-foreground" data-list-count>{result().count}</span>
            </Show>
          </>
        }
      >
        <Show when={props.view.tool === "grep"} fallback={
          <ul data-list-results class="space-y-0.5 font-mono text-xs">
            <For each={result().paths}>{(p) => <li class="break-all">{p}</li>}</For>
          </ul>
        }>
          <ul data-list-results class="space-y-2 font-mono text-xs">
            <For each={result().files}>
              {(f) => (
                <li data-grep-file>
                  <div class="break-all text-foreground">{f.path}</div>
                  <For each={f.matches}>
                    {(m) => (
                      <div class="flex gap-2 text-muted-foreground" data-grep-match>
                        <span class="shrink-0 tabular-nums">{m.line}</span>
                        <span class="whitespace-pre-wrap break-all">{m.text}</span>
                      </div>
                    )}
                  </For>
                </li>
              )}
            </For>
          </ul>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
