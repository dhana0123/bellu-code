import { Button } from "@bellucode/ui";
import { X } from "lucide-solid";
import { createSignal, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import { formatTokens } from "./context-meter";
import { initialUsageWarning, percent, reduceUsageWarning, type UsageWarningEvent } from "./logic/usage-warning";
/**
 * Tray above the Composer shown while the context is at least 80 percent full. Usage comes from
 * `session.context`, refreshed on step, idle and compaction events. Compact calls `session.compact`
 * and Dismiss silences the tray until usage falls below the threshold and rises again.
 */
export function UsageWarning(props: { sessionId: string }) {
  const client = useClient();
  const events = useEvents();
  const [state, setState] = createSignal(initialUsageWarning);
  const [usage, setUsage] = createSignal({ used: 0, limit: 0 });
  const [working, setWorking] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  const send = (e: UsageWarningEvent) => setState((s) => reduceUsageWarning(s, e));
  const load = () => {
    const id = props.sessionId;
    Promise.resolve()
      .then(() => client.session.context(id))
      .then(
        (c) => {
          if (id !== props.sessionId) return;
          setUsage({ used: c.used, limit: c.limit });
          send({ type: "usage", used: c.used, limit: c.limit });
        },
        () => {},
      );
  };
  onMount(() => {
    load();
    const off = events.listen((e) => {
      const sid = (e.data as { session_id?: string } | undefined)?.session_id;
      if (sid === props.sessionId && (e.type === "step.ended" || e.type === "session.idle" || e.type === "compaction.ended")) load();
    });
    onCleanup(off);
  });
  const compact = async () => {
    if (working()) return;
    setWorking(true);
    try {
      await client.session.compact(props.sessionId, {});
      setError(null);
      send({ type: "compacted" });
    } catch (e) {
      setError(describeError(e));
    } finally {
      setWorking(false);
    }
  };
  return (
    <Show when={state().visible}>
      <div
        role="status"
        data-component="usage-warning"
        class="mx-auto flex w-full max-w-3xl flex-wrap items-center gap-2 rounded-lg border border-hairline bg-layer-2 px-3 py-2 text-[13px] leading-4"
      >
        <span class="min-w-0 flex-1 text-foreground">
          {`Context is ${percent(usage().used, usage().limit)}% full (~${formatTokens(usage().used)} of ${formatTokens(usage().limit)} tokens). Compact the conversation to make room.`}
          <Show when={error()}>{(m) => <span class="block text-danger">{m()}</span>}</Show>
        </span>
        <Button variant="secondary" size="sm" disabled={working()} onClick={() => void compact()} class="h-6 px-2">
          Compact
        </Button>
        <Button
          variant="ghost"
          aria-label="Dismiss"
          onClick={() => send({ type: "dismiss" })}
          class="size-6 shrink-0 p-0 text-icon-muted hover:bg-hover hover:text-foreground"
        >
          <X size={13} />
        </Button>
      </div>
    </Show>
  );
}
