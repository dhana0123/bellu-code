import type { Part } from "@bellucode/client";
import { Button, CubeLoader } from "@bellucode/ui";
import { createEffect, createMemo, createSignal, For, onCleanup, Show } from "solid-js";
import { BackgroundIndicator } from "./background-indicator";
import type { LiveState } from "./logic/deltas";
import { type BackgroundActivity, timelineSettings } from "./logic/timeline-settings";
import { activityText, latestTodos, runningSubagents, todoCounts } from "./logic/status-strip";

const ALIGN: Record<Exclude<BackgroundActivity, "off">, string> = { left: "justify-start", center: "justify-center", right: "justify-end" };
const MARKS: Record<string, string> = { completed: "completed", in_progress: "in progress", pending: "pending", cancelled: "cancelled" };

/**
 * Strip above the Composer: todo pill (expands to the list), running subagents with links to
 * their sessions, the activity chip, and the background indicator. One polite live region;
 * every chip carries text. `align` places the background indicator on its own full-width row
 * (start, center or end); `off` hides only the indicator (Req 13.2, 13.4). It defaults to
 * `timelineSettings().backgroundActivity`.
 */
export function StatusStrip(props: {
  sessionId: string;
  parts: readonly Part[];
  live?: Pick<LiveState, "preparing">;
  busy: boolean;
  align?: BackgroundActivity;
}) {
  const align = () => props.align ?? timelineSettings().backgroundActivity;
  const [open, setOpen] = createSignal(false);
  const todos = createMemo(() => latestTodos(props.parts));
  const counts = createMemo(() => todoCounts(todos()));
  const subagents = createMemo(() => runningSubagents(props.parts));
  const activity = createMemo(() => activityText(props.live, props.busy, props.parts));
  // Seconds since the turn started, ticking while it runs.
  const [since, setSince] = createSignal(0);
  const [now, setNow] = createSignal(Date.now());
  createEffect(() => {
    if (!props.busy) return setSince(0);
    if (since() === 0) setSince(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    onCleanup(() => clearInterval(t));
  });
  const elapsed = () => {
    if (!since()) return "";
    const sec = Math.max(0, Math.floor((now() - since()) / 1000));
    return sec < 60 ? `${sec}s` : `${Math.floor(sec / 60)}m ${sec % 60}s`;
  };
  return (
    <div role="status" aria-live="polite" data-component="status-strip" class="flex min-w-0 flex-wrap items-center gap-2 empty:hidden">
      <Show when={counts().total > 0}>
        <div class="flex min-w-0 flex-col gap-1">
          <Button
            variant="outline"
            size="sm"
            class="h-7 max-w-full rounded-lg px-3 text-[12px]"
            data-todo-pill
            aria-expanded={open()}
            onClick={() => setOpen((v) => !v)}
          >
            <span class="shrink-0">Todos {counts().done}/{counts().total}</span>
            <Show when={counts().active}>{(a) => <span class="ml-2 truncate text-muted-foreground">{a().content}</span>}</Show>
          </Button>
          <Show when={open()}>
            <ul data-todo-list class="space-y-1 rounded-lg border border-hairline bg-layer-1 px-3 py-2 text-xs">
              <For each={todos()}>
                {(t) => (
                  <li data-todo-item data-todo-status={t.status} class="flex items-start gap-2">
                    <span class="shrink-0 text-muted-foreground">{MARKS[t.status] ?? t.status}:</span>
                    <span class="min-w-0 break-words text-foreground">{t.content}</span>
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </div>
      </Show>
      <Show when={subagents().length > 0}>
        <div data-subagent-bar class="flex min-w-0 flex-wrap items-center gap-2 rounded-lg border border-hairline bg-layer-1 px-3 py-1 text-[12px] leading-4 text-muted-foreground">
          <span class="shrink-0">Subagents running</span>
          <For each={subagents()}>
            {(s) => (
              <a href={`/session/${s.sessionId}`} data-subagent={s.sessionId} class="truncate text-foreground hover:underline">
                {s.tool}
              </a>
            )}
          </For>
        </div>
      </Show>
      <Show when={activity()}>
        <span
          data-activity-chip
          class="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-md border border-hairline bg-layer-1 px-2 py-1 text-[12px] leading-4 text-muted-foreground"
        >
          <CubeLoader size={14} />
          <span data-activity-label class="text-shimmer min-w-0 truncate">{activity()}</span>
          <Show when={elapsed()}>
            <span data-activity-elapsed class="shrink-0 tabular-nums text-fg-faint">{elapsed()}</span>
          </Show>
        </span>
      </Show>
      <Show when={align() !== "off" && ALIGN[align() as Exclude<BackgroundActivity, "off">]}>
        {(cls) => (
          <div data-background-row data-align={align()} class={`flex w-full min-w-0 empty:hidden ${cls()}`}>
            <BackgroundIndicator sessionId={props.sessionId} />
          </div>
        )}
      </Show>
    </div>
  );
}
