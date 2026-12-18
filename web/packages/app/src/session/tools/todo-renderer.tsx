import { For, Show } from "solid-js";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
export type TodoEntry = { content: string; status: string };
const MARKS: Record<string, { mark: string; label: string }> = {
  completed: { mark: "✓", label: "completed" },
  in_progress: { mark: "▶", label: "in progress" },
  pending: { mark: "○", label: "pending" },
  cancelled: { mark: "✕", label: "cancelled" },
};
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
/** Renderer for `todo`: a checklist whose states differ by glyph and text label, not colour alone. */
export function TodoRenderer(props: ToolRendererProps) {
  const todos = () => parseTodos(props.view.input, props.view.metadata);
  return (
    <Show when={todos()} fallback={<GenericRenderer {...props} />}>
      {(list) => (
        <Collapsible
          part="tool"
          status={props.view.status}
          open
          header={
            <>
              <StatusIcon status={props.view.status} />
              <span class="font-mono text-xs">todo</span>
              <span class="shrink-0 text-xs text-muted-foreground" data-todo-count>
                {list().filter((t) => t.status === "completed").length}/{list().length}
              </span>
            </>
          }
        >
          <Show when={list().length} fallback={<div class="text-xs text-muted-foreground">Todos cleared</div>}>
            <ul class="space-y-1 text-xs">
              <For each={list()}>
                {(t) => {
                  const m = () => MARKS[t.status] ?? MARKS.pending!;
                  return (
                    <li data-todo-item data-todo-status={t.status} class="flex items-start gap-2">
                      <span aria-hidden="true" data-todo-mark class="w-4 shrink-0 text-center font-mono">{m().mark}</span>
                      <span class="sr-only">{m().label}: </span>
                      <span classList={{ "text-muted-foreground line-through": t.status === "completed" || t.status === "cancelled", "font-medium text-foreground": t.status === "in_progress" }}>{t.content}</span>
                    </li>
                  );
                }}
              </For>
            </ul>
          </Show>
        </Collapsible>
      )}
    </Show>
  );
}
