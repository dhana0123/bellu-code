import type { Schedule } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { Clock, Pause, Play, Plus, Trash2 } from "lucide-solid";
import { createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import {
  applyScheduleEvent,
  buildCondition,
  buildWhen,
  describeCondition,
  describeWhen,
  scheduleLine,
  sortSchedules,
  WHEN_KINDS,
  type ConditionKind,
  type ConditionMode,
  type WhenKind,
} from "./logic/schedule";

const ACTION =
  "inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";
const FIELD =
  "min-w-0 rounded-md border border-hairline bg-background px-2 py-1 text-[12px] leading-4 text-foreground outline-none " +
  "placeholder:text-fg-faint focus-visible:ring-2 focus-visible:ring-ring";

/** The schedules of a session: prompts it receives later or on a repeat, with a form to add one. */
export function SchedulesPanel(props: { sessionId: string }) {
  const client = useClient();
  const events = useEvents();
  const [list, setList] = createSignal<readonly Schedule[]>([]);
  const [error, setError] = createSignal<string | null>(null);
  const [adding, setAdding] = createSignal(false);
  const [kind, setKind] = createSignal<WhenKind>("in");
  const [value, setValue] = createSignal("");
  const [prompt, setPrompt] = createSignal("");
  const [working, setWorking] = createSignal(false);
  const [now, setNow] = createSignal(Date.now());
  const [condMode, setCondMode] = createSignal<ConditionMode>("none");
  const [condKind, setCondKind] = createSignal<ConditionKind>("run");
  const [condText, setCondText] = createSignal("");
  const [condIs, setCondIs] = createSignal("");

  const load = async () => {
    try {
      setList((await client.schedule.list({ session_id: props.sessionId })).data ?? []);
      setError(null);
    } catch (e) {
      setError(describeError(e));
    }
  };
  onMount(() => {
    void load();
    const off = events.listen((event) => {
      const next = applyScheduleEvent(list(), props.sessionId, event);
      if (next) setList(next);
    });
    const timer = setInterval(() => setNow(Date.now()), 30_000);
    onCleanup(() => {
      off();
      clearInterval(timer);
    });
  });

  const act = async (action: () => Promise<unknown>) => {
    if (working()) return;
    setWorking(true);
    setError(null);
    try {
      await action();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(false);
    }
  };
  const create = () => {
    const mode = condMode();
    // An until schedule may leave when empty: it polls every 30 seconds.
    const when = mode === "until" && !value().trim() ? undefined : buildWhen(kind(), value());
    if (typeof when === "string") return setError(when);
    if (!prompt().trim()) return setError("Write the prompt the session receives.");
    const cond = mode === "none" ? undefined : buildCondition(condKind(), condText(), condIs());
    if (typeof cond === "string") return setError(cond);
    void act(async () => {
      await client.schedule.create({
        session_id: props.sessionId,
        ...(when ? { when } : {}),
        ...(cond ? { [mode]: cond } : {}),
        prompt: prompt().trim(),
      });
      setAdding(false);
      setValue("");
      setPrompt("");
      setCondMode("none");
      setCondText("");
      setCondIs("");
      await load();
    });
  };
  const placeholder = () => WHEN_KINDS.find((k) => k.id === kind())?.placeholder ?? "";

  return (
    <section data-component="schedules-panel" aria-label="Schedules" class="flex min-h-0 flex-1 flex-col">
      <div class="flex h-9 shrink-0 items-center gap-2 border-b border-hairline px-3 text-[12px] leading-4 text-muted-foreground">
        <span class="min-w-0 flex-1 truncate">Prompts this session receives later</span>
        <button type="button" data-schedule-new class={ACTION} onClick={() => setAdding(!adding())}>
          <Plus size={12} /> Schedule
        </button>
      </div>
      <Show when={adding()}>
        <form
          data-schedule-form
          class="flex flex-col gap-2 border-b border-hairline px-3 py-2.5"
          onSubmit={(e) => {
            e.preventDefault();
            create();
          }}
        >
          <div class="flex items-center gap-1.5">
            <select aria-label="When" value={kind()} onChange={(e) => setKind(e.currentTarget.value as WhenKind)} class={FIELD}>
              <For each={WHEN_KINDS}>{(k) => <option value={k.id}>{k.label}</option>}</For>
            </select>
            <input aria-label="Time" value={value()} onInput={(e) => setValue(e.currentTarget.value)} placeholder={placeholder()} class={cn(FIELD, "flex-1 font-mono")} />
          </div>
          <div class="flex items-center gap-1.5">
            <select aria-label="Condition" value={condMode()} onChange={(e) => setCondMode(e.currentTarget.value as ConditionMode)} class={FIELD}>
              <option value="none">Always</option>
              <option value="if">Only if a check passes</option>
              <option value="until">Until a check passes</option>
            </select>
            <Show when={condMode() !== "none"}>
              <select aria-label="Check kind" value={condKind()} onChange={(e) => setCondKind(e.currentTarget.value as ConditionKind)} class={FIELD}>
                <option value="run">Shell command</option>
                <option value="code">Code</option>
              </select>
            </Show>
          </div>
          <Show when={condMode() !== "none"}>
            <textarea
              aria-label="Check"
              rows={condKind() === "code" ? 4 : 1}
              value={condText()}
              onInput={(e) => setCondText(e.currentTarget.value)}
              placeholder={condKind() === "code" ? "const r = await tools.read({path: 'status.txt'})\nreturn r.includes('ready')" : "test -f build/done"}
              class={cn(FIELD, "resize-none font-mono")}
            />
            <Show when={condKind() === "run"}>
              <input
                aria-label="Expected output"
                value={condIs()}
                onInput={(e) => setCondIs(e.currentTarget.value)}
                placeholder="Expected output (optional; else exit 0 passes)"
                class={cn(FIELD, "font-mono")}
              />
            </Show>
          </Show>
          <textarea
            aria-label="Prompt"
            rows={3}
            value={prompt()}
            onInput={(e) => setPrompt(e.currentTarget.value)}
            placeholder="Check the CI run and fix what failed"
            class={cn(FIELD, "resize-none")}
          />
          <div class="flex justify-end gap-1">
            <button type="button" class={ACTION} onClick={() => setAdding(false)} disabled={working()}>
              Cancel
            </button>
            <button type="submit" class={cn(ACTION, "text-foreground")} disabled={working()}>
              Create
            </button>
          </div>
        </form>
      </Show>
      <Show when={error()}>
        <p role="alert" class="px-3 py-2 text-[12px] leading-4 text-danger">{error()}</p>
      </Show>
      <Show when={list().length > 0} fallback={<p data-slot="empty" class="px-3 py-4 text-[13px] text-muted-foreground">No schedules yet.</p>}>
        <ul class="min-h-0 flex-1 overflow-y-auto">
          <For each={sortSchedules(list())}>
            {(s) => (
              <li data-schedule={s.id} data-status={s.status} class="flex gap-2 border-b border-hairline px-3 py-2 last:border-b-0">
                <Clock size={13} class={cn("mt-0.5 shrink-0", s.status === "active" ? "text-info" : "text-icon-muted")} />
                <div class="min-w-0 flex-1">
                  <p class="truncate text-[13px] leading-4 text-foreground" title={s.prompt}>{s.name || s.prompt}</p>
                  <p class="mt-0.5 truncate font-mono text-[11px] leading-4 text-fg-faint">
                    {describeWhen(s.when)}
                    <Show when={describeCondition(s)}>{(c) => <span data-slot="schedule-condition">, {c()}</span>}</Show>
                  </p>
                  <Show when={s.last_output}>
                    <p data-slot="schedule-output" class="mt-0.5 truncate font-mono text-[11px] leading-4 text-fg-faint" title={s.last_output}>
                      {s.last_output}
                    </p>
                  </Show>
                  <p data-slot="schedule-status" class="mt-0.5 text-[11px] leading-4 text-muted-foreground">{scheduleLine(s, now())}</p>
                </div>
                <Show when={s.status !== "done"}>
                  <button
                    type="button"
                    aria-label={s.status === "paused" ? "Resume" : "Pause"}
                    title={s.status === "paused" ? "Resume" : "Pause"}
                    disabled={working()}
                    class={ACTION}
                    onClick={() => void act(() => (s.status === "paused" ? client.schedule.resume(s.id) : client.schedule.pause(s.id)))}
                  >
                    {s.status === "paused" ? <Play size={12} /> : <Pause size={12} />}
                  </button>
                </Show>
                <button
                  type="button"
                  aria-label="Delete"
                  title="Delete"
                  disabled={working()}
                  class={ACTION}
                  onClick={() => void act(async () => {
                    await client.schedule.delete(s.id);
                    setList(list().filter((x) => x.id !== s.id));
                  })}
                >
                  <Trash2 size={12} />
                </button>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </section>
  );
}
