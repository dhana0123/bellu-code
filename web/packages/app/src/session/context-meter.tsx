import type { SessionContext } from "@bellucode/client";
import { cn, Popover, PopoverContent, PopoverTrigger } from "@bellucode/ui";
import { X } from "lucide-solid";
import { createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { useClient, useEvents } from "../events/provider";

/** Label and theme colour of each usage category, in display order. */
export const USAGE_KINDS: Record<string, { label: string; bg: string; fill: string }> = {
  system: { label: "System prompt", bg: "usage-system", fill: "usage-system" },
  tools: { label: "Tool definitions", bg: "usage-tools", fill: "usage-tools" },
  rules: { label: "Rules", bg: "usage-rules", fill: "usage-rules" },
  skills: { label: "Skills", bg: "usage-skills", fill: "usage-skills" },
  mcp: { label: "MCP tools", bg: "usage-mcp", fill: "usage-mcp" },
  subagents: { label: "Subagent definitions", bg: "usage-subagents", fill: "usage-subagents" },
  conversation: { label: "Conversation", bg: "usage-conversation", fill: "usage-conversation" },
};

/** 1234 → "1.2K", 256000 → "256K", 1500000 → "1.5M". */
export function formatTokens(n: number): string {
  if (n < 1000) return String(Math.max(0, Math.round(n)));
  if (n < 1_000_000) {
    const k = n / 1000;
    return `${k >= 100 || Number.isInteger(k) ? Math.round(k) : k.toFixed(1)}K`;
  }
  const m = n / 1_000_000;
  return `${Number.isInteger(m) ? m : m.toFixed(1)}M`;
}

/** Whole percent of the window in use, 0 when the limit is unknown. Never above 100. */
export function percentFull(used: number, limit: number): number {
  if (limit <= 0) return 0;
  return Math.min(100, Math.round((used / limit) * 100));
}

/** USD amount: "$0.00", "$1.24", and four decimals below one cent ("$0.0042"). */
export function formatCost(n: number): string {
  const v = Number.isFinite(n) && n > 0 ? n : 0;
  const digits = v > 0 && v < 0.01 ? 4 : 2;
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: digits, maximumFractionDigits: digits }).format(v);
}
const R = 6;
const CIRCLE = 2 * Math.PI * R;

/** The bar's segments as x/width in a 0–1000 view box, one per non-empty category. */
export function barSegments(ctx: Pick<SessionContext, "parts" | "used" | "limit">) {
  const scale = Math.max(ctx.limit, ctx.used, 1);
  let x = 0;
  return (ctx.parts ?? [])
    .filter((p) => p.tokens > 0)
    .map((p) => {
      const width = (p.tokens / scale) * 1000;
      const seg = { kind: p.kind, x, width };
      x += width;
      return seg;
    });
}

/** Usage bar, per-category legend and the estimate note, shared by the meter popover and the Context tab. */
export function UsageBreakdown(props: { ctx: SessionContext }) {
  const pct = () => percentFull(props.ctx.used, props.ctx.limit);
  return (
    <>
      <svg viewBox="0 0 1000 6" preserveAspectRatio="none" class="h-1.5 w-full overflow-hidden rounded-full" role="img" aria-label={`${pct()}% of the context window in use`}>
        <rect x="0" y="0" width="1000" height="6" class="fill-layer-3" />
        <For each={barSegments(props.ctx)}>
          {(s) => <rect x={s.x} y="0" width={s.width} height="6" class={USAGE_KINDS[s.kind]?.fill ?? "fill-fg-faint"} />}
        </For>
      </svg>
      <ul class="flex flex-col gap-1.5 pt-0.5">
        <For each={props.ctx.parts ?? []}>
          {(p) => (
            <li data-usage-kind={p.kind} class="flex items-center gap-2">
              <span aria-hidden="true" class={cn("size-2.5 shrink-0 rounded-sm", USAGE_KINDS[p.kind]?.bg ?? "bg-fg-faint")} />
              <span class="min-w-0 flex-1 truncate text-foreground">{USAGE_KINDS[p.kind]?.label ?? p.kind}</span>
              <span class="text-muted-foreground tabular-nums">{formatTokens(p.tokens)}</span>
            </li>
          )}
        </For>
      </ul>
      <Show when={!props.ctx.measured}>
        <p class="text-[11px] text-fg-faint">Estimated from text size until the model reports its first token count.</p>
      </Show>
    </>
  );
}

/**
 * Ring in the composer footer showing how full the model's context window is. Clicking it opens
 * the breakdown by category. The numbers come from GET /api/session/{id}/context and refresh when
 * a step ends.
 */
export function ContextMeter(props: { sessionId: string; busy?: boolean }) {
  const client = useClient();
  const events = useEvents();
  const [ctx, setCtx] = createSignal<SessionContext | null>(null);
  const [cost, setCost] = createSignal<number | null>(null);
  const [open, setOpen] = createSignal(false);
  const load = () => {
    const id = props.sessionId;
    Promise.resolve()
      .then(() => client.session.context(id))
      .then((c) => id === props.sessionId && setCtx(c), () => {});
    Promise.resolve()
      .then(() => client.session.stats(id))
      .then((st) => id === props.sessionId && setCost(st.cost), () => {});
  };
  onMount(() => {
    load();
    const off = events.listen((e) => {
      const sid = (e.data as { session_id?: string } | undefined)?.session_id;
      if (sid === props.sessionId && (e.type === "step.ended" || e.type === "session.idle" || e.type === "compaction.ended")) load();
    });
    onCleanup(off);
  });
  const pct = () => percentFull(ctx()?.used ?? 0, ctx()?.limit ?? 0);
  const tone = () => (pct() >= 95 ? "stroke-danger" : pct() >= 80 ? "stroke-warning" : "stroke-foreground");
  const summary = () => {
    const c = ctx();
    if (!c) return "Context usage";
    return c.limit > 0 ? `Context ${pct()}% full` : `Context ~${formatTokens(c.used)} tokens`;
  };
  return (
    <Popover open={open()} onOpenChange={(v) => (setOpen(v), v && load())} placement="top-end" gutter={8}>
      <PopoverTrigger
        aria-label={summary()}
        title={summary()}
        data-context-meter={pct()}
        class="inline-flex size-6 items-center justify-center rounded-md transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[expanded]:bg-hover"
      >
        <svg viewBox="0 0 16 16" class={cn("size-4 -rotate-90", props.busy && "animate-pulse")} aria-hidden="true">
          <circle cx="8" cy="8" r={R} fill="none" stroke-width="2" class="stroke-layer-3" />
          <circle
            cx="8"
            cy="8"
            r={R}
            fill="none"
            stroke-width="2"
            stroke-linecap="round"
            stroke-dasharray={`${(Math.max(pct(), ctx() ? 2 : 0) / 100) * CIRCLE} ${CIRCLE}`}
            class={cn("transition-all duration-300", tone())}
          />
        </svg>
      </PopoverTrigger>
      <PopoverContent class="w-[min(36rem,calc(100vw-2rem))] rounded-lg border border-hairline p-3">
        <div data-component="context-usage" class="flex flex-col gap-2.5 text-[13px] leading-4">
          <div class="flex items-center gap-2">
            <span class="font-medium text-foreground">Context usage</span>
            <Show when={ctx()?.model}>
              {(m) => <span class="min-w-0 flex-1 truncate text-[12px] text-muted-foreground">{m()}</span>}
            </Show>
            <span class="flex-1" />
            <button
              type="button"
              aria-label="Close"
              onClick={() => setOpen(false)}
              class="inline-flex size-6 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <X size={13} />
            </button>
          </div>
          <Show when={ctx()} fallback={<p class="text-muted-foreground">Loading…</p>}>
            {(c) => (
              <>
                <div class="flex items-center justify-between text-[12px]">
                  <span data-context-percent class="text-foreground">{c().limit > 0 ? `${pct()}% full` : "Window size unknown"}</span>
                  <span class="text-muted-foreground">
                    ~{formatTokens(c().used)}
                    <Show when={c().limit > 0}> / {formatTokens(c().limit)}</Show> tokens
                  </span>
                </div>
                <Show when={cost() !== null}>
                  <div class="flex items-center justify-between text-[12px]">
                    <span class="text-muted-foreground">Session cost</span>
                    <span data-context-cost class="text-foreground tabular-nums">{formatCost(cost() ?? 0)}</span>
                  </div>
                </Show>
                <UsageBreakdown ctx={c()} />
              </>
            )}
          </Show>
        </div>
      </PopoverContent>
    </Popover>
  );
}
