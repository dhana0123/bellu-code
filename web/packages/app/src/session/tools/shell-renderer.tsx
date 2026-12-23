import { cn, IsoLoader } from "@bellucode/ui";
import { ArrowDown } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, onCleanup, Show } from "solid-js";
import { useLive } from "../live-context";
import { shellOutputFor } from "../logic/deltas";
import { timelineSettings } from "../logic/timeline-settings";
import { parseAnsi, type AnsiRun } from "../logic/ansi";
import { formatDuration } from "../logic/duration";
import { shouldFollow } from "../view-helpers";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
export const SHELL_LINE_CAP = 2000;
/** Last `cap` lines of text; `hidden` is how many leading lines were dropped. */
export function capLines(text: string, cap = SHELL_LINE_CAP): { text: string; hidden: number } {
  const lines = text.split("\n");
  if (lines.length <= cap) return { text, hidden: 0 };
  return { text: lines.slice(-cap).join("\n"), hidden: lines.length - cap };
}
function runClass(r: AnsiRun): string {
  return cn(
    r.fg && `ansi-fg-${r.fg}`,
    r.bg && `ansi-bg-${r.bg}`,
    r.bold && "font-bold",
    r.dim && "opacity-70",
    r.italic && "italic",
    r.underline && "underline",
  );
}
/** Renderer for `shell`: command, exit code, ANSI-styled output, live output while running. */
export function ShellRenderer(props: ToolRendererProps) {
  const command = () => {
    const c = parseInput(props.view.input)?.command;
    return typeof c === "string" && c ? c : "";
  };
  const running = () => props.view.status === "running";
  const live = useLive();
  const output = () => (running() ? shellOutputFor(live ?? { preparing: [], retry: null, compaction: null, shellOutput: {} }, props.part.id) : (props.view.output ?? ""));
  const [expanded, setExpanded] = createSignal(false);
  const capped = createMemo(() => (expanded() ? { text: output(), hidden: 0 } : capLines(output())));
  const runs = createMemo(() => parseAnsi(capped().text));
  const exit = () => {
    const e = props.view.metadata?.exit;
    return typeof e === "number" ? e : undefined;
  };
  const [now, setNow] = createSignal(Date.now());
  createEffect(() => {
    if (!running()) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    onCleanup(() => clearInterval(t));
  });
  const elapsed = () => formatDuration(running() ? now() - props.part.time_created : props.part.time_updated - props.part.time_created);
  let box: HTMLPreElement | undefined;
  const [following, setFollowing] = createSignal(true);
  const toBottom = () => {
    if (box) box.scrollTop = box.scrollHeight;
  };
  createEffect(
    on(
      () => capped().text,
      () => {
        if (running() && following()) queueMicrotask(toBottom);
      },
      { defer: true },
    ),
  );
  return (
    <Show when={command()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        memoryKey={props.part.id}
        open={running() || props.view.status === "error" || timelineSettings().detail.shell.details === "expanded"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">shell</span>
            <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-shell-command>{command()}</span>
            <Show when={exit() !== undefined}>
              <span data-shell-exit class={cn("shrink-0 font-mono text-xs", exit() === 0 ? "text-muted-foreground" : "text-danger")}>{`exit ${exit()}`}</span>
            </Show>
            <Show when={elapsed()}>
              <span data-shell-elapsed class="shrink-0 text-xs text-muted-foreground">{elapsed()}</span>
            </Show>
          </>
        }
      >
        <Show when={running() && !output()}>
          <div data-shell-running class="flex items-center gap-2 text-xs text-muted-foreground">
            <IsoLoader size={12} />
            <span>{`Running${elapsed() ? ` ${elapsed()}` : ""}`}</span>
          </div>
        </Show>
        <Show when={output()}>
          <div class="relative">
            <Show when={capped().hidden > 0}>
              <p class="mb-1 text-xs text-muted-foreground">{`Showing the last ${SHELL_LINE_CAP} lines (${capped().hidden} hidden)`}</p>
            </Show>
            <pre
              ref={box}
              data-shell-output
              onScroll={(e) => setFollowing(shouldFollow(e.currentTarget))}
              class="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md bg-layer-2 p-2 font-mono text-xs"
            >
              <For each={runs()}>{(r) => <span class={runClass(r)}>{r.text}</span>}</For>
            </pre>
            <Show when={running() && !following()}>
              <button
                type="button"
                data-shell-follow
                onClick={() => {
                  setFollowing(true);
                  toBottom();
                }}
                class="absolute bottom-2 right-3 inline-flex items-center gap-1 rounded-md border border-hairline bg-background px-2 py-1 text-xs text-foreground shadow-float focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <ArrowDown size={12} />
                Follow output
              </button>
            </Show>
          </div>
          <Show when={capped().hidden > 0 || (expanded() && output().split("\n").length > SHELL_LINE_CAP)}>
            <button
              type="button"
              data-shell-expand
              aria-expanded={expanded()}
              onClick={() => setExpanded(!expanded())}
              class="rounded-md text-xs text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {expanded() ? "Show last 2000 lines" : "Show full output"}
            </button>
          </Show>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
