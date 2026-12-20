import type { SessionContext, SessionStatsResponse } from "@bellucode/client";
import { Download } from "lucide-solid";
import { createSignal, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { UsageBreakdown } from "./context-meter";
import { RawMessagesSection, SystemPromptSection } from "./context-raw";
import { ContextStats } from "./context-stats";
import { exportFilename } from "./logic/export";

/** Right-dock tab: session statistics, usage breakdown, system prompt, raw messages and export. */
export function ContextTab(props: { sessionId: string }) {
  const client = useClient();
  const events = useEvents();
  const [stats, setStats] = createSignal<SessionStatsResponse | null>(null);
  const [ctx, setCtx] = createSignal<SessionContext | null>(null);
  const [error, setError] = createSignal<string | null>(null);
  const [version, setVersion] = createSignal(0);
  const load = () => {
    const id = props.sessionId;
    setError(null);
    Promise.resolve()
      .then(() => client.session.stats(id))
      .then((s) => id === props.sessionId && (setStats(s), setError(null)), (e) => setError(describeError(e)));
    Promise.resolve()
      .then(() => client.session.context(id))
      .then((c) => id === props.sessionId && setCtx(c), () => {});
    setVersion((v) => v + 1);
  };
  onMount(() => {
    load();
    const off = events.listen((e) => {
      const sid = (e.data as { session_id?: string } | undefined)?.session_id;
      if (sid === props.sessionId && (e.type === "step.ended" || e.type === "session.idle" || e.type === "compaction.ended")) load();
    });
    onCleanup(off);
  });
  const exportJson = async () => {
    try {
      const data = await client.session.export(props.sessionId);
      const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }));
      const a = document.createElement("a");
      a.href = url;
      a.download = exportFilename(data.session?.title, props.sessionId);
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      setError(describeError(e));
    }
  };
  return (
    <div data-component="context-tab" class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-3 text-[13px] leading-4">
      <div class="flex items-center">
        <span class="flex-1 font-medium text-foreground">Session context</span>
        <button
          type="button"
          onClick={exportJson}
          class="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Download size={13} />
          Export
        </button>
      </div>
      <Show when={error()}>
        {(e) => (
          <div role="alert" data-slot="context-error" class="flex items-center gap-2 text-[12px]">
            <span class="min-w-0 flex-1 text-danger">{e()}</span>
            <button
              type="button"
              onClick={load}
              class="inline-flex h-6 shrink-0 items-center rounded-md px-2 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Retry
            </button>
          </div>
        )}
      </Show>
      {/* "Loading…" only while a request is pending; a failed load shows its error and Retry instead. */}
      <Show when={stats()} fallback={<Show when={!error()}><p class="text-muted-foreground">Loading…</p></Show>}>
        {(s) => <ContextStats stats={s()} />}
      </Show>
      <Show when={ctx()}>
        {(c) => (
          <div class="flex flex-col gap-2.5">
            <UsageBreakdown ctx={c()} />
          </div>
        )}
      </Show>
      <SystemPromptSection sessionId={props.sessionId} version={version} />
      <RawMessagesSection sessionId={props.sessionId} version={version} />
    </div>
  );
}
