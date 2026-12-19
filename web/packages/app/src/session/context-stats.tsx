import type { SessionStatsResponse } from "@bellucode/client";
import { For } from "solid-js";
import { formatCost, formatTokens } from "./context-meter";

const when = (ms: number) => (ms > 0 ? new Date(ms).toLocaleString() : "-");

/** The label and value pairs of the Context tab, in display order. */
export function statRows(s: SessionStatsResponse): { key: string; label: string; value: string }[] {
  return [
    { key: "model", label: "Model", value: s.model || "-" },
    { key: "provider", label: "Provider", value: s.provider || "-" },
    { key: "limit", label: "Context limit", value: s.limit > 0 ? `${formatTokens(s.limit)} tokens` : "Unknown" },
    { key: "input", label: "Input tokens", value: s.input.toLocaleString() },
    { key: "output", label: "Output tokens", value: s.output.toLocaleString() },
    { key: "reasoning", label: "Reasoning tokens", value: s.reasoning.toLocaleString() },
    { key: "cache_read", label: "Cache read tokens", value: s.cache_read.toLocaleString() },
    { key: "cache_write", label: "Cache write tokens", value: s.cache_write.toLocaleString() },
    { key: "user_messages", label: "User messages", value: s.user_messages.toLocaleString() },
    { key: "assistant_messages", label: "Assistant messages", value: s.assistant_messages.toLocaleString() },
    { key: "cost", label: "Total cost", value: formatCost(s.cost) },
    { key: "created", label: "Created", value: when(s.created) },
    { key: "last_activity", label: "Last activity", value: when(s.last_activity) },
  ];
}

/** Session statistics as a two-column list. */
export function ContextStats(props: { stats: SessionStatsResponse }) {
  return (
    <dl data-component="context-stats" class="grid grid-cols-2 gap-x-4 gap-y-1.5 text-[12px] leading-4">
      <For each={statRows(props.stats)}>
        {(r) => (
          <div data-stat={r.key} class="flex min-w-0 items-baseline justify-between gap-2">
            <dt class="shrink-0 text-muted-foreground">{r.label}</dt>
            <dd class="min-w-0 truncate text-foreground tabular-nums">{r.value}</dd>
          </div>
        )}
      </For>
    </dl>
  );
}
