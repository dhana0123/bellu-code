import { cn } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { formatTodoMarker } from "../logic/tool-display";
import { Collapsible } from "./collapsible";
import { BlockHeaderText, InlineToolRow } from "./inline-row";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
export type TodoEntry = { content: string; status: string };
/** Reads the checklist from metadata.todos, falling back to the call input while no metadata exists. */
export function parseTodos(input: string, metadata?: Record<string, unknown>): TodoEntry[] | null {
  const raw = Array.isArray(metadata?.todos) ? metadata!.todos : parseInput(input)?.todos;
  if (!Array.isArray(raw)) return null;
  const out: TodoEntry[] = [];
  for (const t of raw) {
    const o = t && typeof t === "object" ? (t as Record<string, unknown>) : null;
    if (!o || typeof o.content !== "string" || typeof o.status !== "string") return null;
    out.push({ content: o.content, status: o.status });
  }
  return out;
}
/** Renderer for `todo`: the completed block `# Todos` with OpenCode markers, else one inline row. */
export function TodoRenderer(props: ToolRendererProps) {
  const todos = () => parseTodos(props.view.input, props.view.metadata);
  const block = () => {
    const list = todos();
    return props.view.status === "completed" && list && list.length > 0 ? list : undefined;
  };
  return (
    <Show when={block()} fallback={<InlineToolRow view={props.view} />}>
      {(list) => (
        <Collapsible
          part="tool"
          status={props.view.status}
          memoryKey={props.part.id}
          open
          header={<BlockHeaderText text="# Todos" status={props.view.status} />}
        >
          <ul class="space-y-0.5 font-mono text-xs">
            <For each={list()}>
              {(t) => (
                <li
                  data-todo-item
                  data-todo-status={t.status}
                  class={cn(
                    "flex items-start gap-2",
                    t.status === "in_progress" ? "text-warning" : "text-muted-foreground",
                    t.status === "cancelled" && "line-through opacity-60",
                  )}
                >
                  <span data-todo-mark class="shrink-0">{formatTodoMarker(t.status)}</span>
                  <span>{t.content}</span>
                </li>
              )}
            </For>
          </ul>
        </Collapsible>
      )}
    </Show>
  );
}
