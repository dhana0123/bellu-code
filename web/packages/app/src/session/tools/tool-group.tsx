import type { Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { ChevronRight, Loader2 } from "lucide-solid";
import { createMemo, createSignal, For, Show } from "solid-js";
import { failedCount, summarize } from "../logic/tool-summary";
import { describePart } from "../parts";
import type { ToolView } from "./registry";
import { ToolCall } from "./tool-call";
import { ToolErrorCard } from "./tool-error-card";

const toolView = (part: Part): ToolView | undefined => {
  const view = describePart(part);
  return view.kind === "tool" ? view : undefined;
};

/**
 * Collapsed summary of two or more consecutive tool calls. The open signal lives here, and children are keyed by part id,
 * so neither this group nor its cards lose state when parts update while a tool runs.
 */
export function ToolGroup(props: { parts: readonly Part[] }) {
  const [open, setOpen] = createSignal(false);
  const views = createMemo(() => props.parts.map(toolView).filter((v): v is ToolView => v !== undefined));
  const summary = () => summarize(views());
  const failed = () => failedCount(views());
  const running = () => views().find((v) => v.status === "running");
  const failedViews = createMemo(() => views().filter((v) => v.status === "error"));
  const ids = createMemo(() => props.parts.filter((p) => toolView(p)?.status !== "error").map((p) => p.id));
  const partFor = (id: string) => props.parts.find((p) => p.id === id);
  return (
    <div data-part="tool-group" data-tool-group data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center gap-2 pe-3">
        <button
          type="button"
          aria-expanded={open()}
          onClick={() => setOpen(!open())}
          class="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          <span data-group-summary class="truncate text-xs text-muted-foreground">{summary()}</span>
        </button>
        <Show when={running()}>
          {(v) => (
            <span data-group-running class="inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
              <Loader2 data-group-spinner aria-hidden="true" class="size-3.5 animate-spin" />
              <span class="font-mono">{v().tool}</span>
            </span>
          )}
        </Show>
        <Show when={failed() > 0}>
          <span data-group-failed class="shrink-0 rounded-md bg-danger/15 px-1.5 py-0.5 text-xs text-danger">{failed()} failed</span>
        </Show>
      </div>
      <For each={failedViews()}>{(view) => <div class="px-3 pb-3"><ToolErrorCard view={view} /></div>}</For>
      <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
          <div class="space-y-2 border-t border-hairline p-3">
            <For each={ids()}>
              {(id) => (
                <Show when={partFor(id)}>
                  {(part) => (
                    <Show when={toolView(part())}>
                      {(view) => <ToolCall part={part()} view={view()} />}
                    </Show>
                  )}
                </Show>
              )}
            </For>
          </div>
        </div>
      </div>
    </div>
  );
}
