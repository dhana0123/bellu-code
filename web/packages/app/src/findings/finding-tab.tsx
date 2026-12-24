import { createEffect, createMemo, createSignal, For, on, onCleanup, Show } from "solid-js";
import { RequestError, type FindingDetail, type FindingsApi } from "@bellucode/client";
import { Badge, Button, toast, type BadgeVariant } from "@bellucode/ui";
import { detailsView } from "./details";
import { FindingCard, isVulnFinding } from "./finding-card";
import type { FixEnv } from "./fix-launcher";
import { defaultFindingsApi, findingLocation, fileHref } from "./location";
import { canSave, CLOSED, statusReducer, type StatusDrawer, type StatusEvent } from "./status-machine";
import { buildStatusRequest } from "./status-request";
import { severityLabel } from "./summary";
import type { Finding, Severity } from "./store";
import { formatWhen, humanize, projectLabel, typeLabel } from "./text";
const STATUS_TEXT: Record<string, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
  completed: "Completed",
};
const SEVERITY_VARIANT: Record<Severity, BadgeVariant> = {
  critical: "sev-critical",
  high: "sev-high",
  medium: "sev-medium",
  low: "sev-low",
  info: "sev-info",
};
/** The end of the chosen day (local time) as an RFC 3339 timestamp, or undefined for an empty or invalid date. */
export function untilTimestamp(date: string): string | undefined {
  if (!date) return undefined;
  const at = new Date(`${date}T23:59:59`);
  return Number.isNaN(at.getTime()) ? undefined : at.toISOString();
}
const messageOf = (error: unknown) => (error instanceof Error && error.message ? error.message : "Could not change the status.");
/** A dock section, as in the session dock: a hairline divider, 13px text, a small muted heading. */
const SECTION = "flex flex-col gap-2 border-t border-hairline px-4 py-4";
const SECTION_TITLE = "m-0 text-[12px] font-medium text-muted-foreground";
/**
 * The finding tab: details, evidence, verification, status control with history, and the copy actions.
 * `onSaved` receives the server's copy of the finding after every accepted change, even when the user has
 * moved on to another finding, so the list row is always updated.
 */
export function FindingTab(props: {
  finding: Finding;
  onOpenFile?: () => void;
  api?: FindingsApi;
  onSaved?: (updated: FindingDetail) => void;
  /** Called with the full record once it is loaded, so the dock can reuse its details. */
  onLoaded?: (loaded: FindingDetail) => void;
  /** Changes when the finding changed on the server; the details and history reload quietly. */
  reloadKey?: number;
  /** Starts a Bellu Code session that fixes the finding. */
  onFix?: () => void;
  /** A fix session is being started. */
  fixing?: boolean;
  /** Where the vulnerability card's Fix button starts its session; the app's own by default. */
  fixEnv?: FixEnv;
}) {
  const api = () => props.api ?? (fallbackApi ??= defaultFindingsApi());
  const [drawer, setDrawer] = createSignal<StatusDrawer>(CLOSED);
  const [detail, setDetail] = createSignal<FindingDetail | undefined>();
  const [status, setStatus] = createSignal<string>(props.finding.status);
  const [reason, setReason] = createSignal("");
  const [until, setUntil] = createSignal("");
  let attempts = 0;
  const dispatch = (event: StatusEvent) => setDrawer((state) => statusReducer(state, event));
  const isCurrent = (attempt: number) => {
    const state = drawer();
    return state.kind === "open" && state.attempt === attempt;
  };

  // A memo only notifies when the id changes, so a refreshed row does not reload the history.
  const findingId = createMemo(() => props.finding.id);
  // Opening a finding (a new id) starts a new attempt and loads its history once.
  createEffect(
    on(
      findingId,
      (id) => {
        const attempt = ++attempts;
        setDetail(undefined);
        setStatus(props.finding.status);
        setReason("");
        setUntil("");
        dispatch({ type: "open", id, attempt });
        api()
          .get(id)
          .then((loaded) => {
            if (!isCurrent(attempt)) return;
            setDetail(loaded);
            props.onLoaded?.(loaded);
            setStatus(loaded.status);
            dispatch({ type: "history-loaded", attempt, events: loaded.events ?? [] });
          })
          .catch((error: unknown) => dispatch({ type: "history-failed", attempt, message: messageOf(error) }));
      },
    ),
  );
  // A live change of this finding reloads its details and history in place: no reset, no loading state.
  createEffect(
    on(
      () => props.reloadKey,
      () => {
        const attempt = attempts;
        const untouched = status() === (detail()?.status ?? props.finding.status);
        api()
          .get(props.finding.id)
          .then((loaded) => {
            if (!isCurrent(attempt)) return;
            setDetail(loaded);
            props.onLoaded?.(loaded);
            if (untouched) setStatus(loaded.status);
            dispatch({ type: "history-loaded", attempt, events: loaded.events ?? [] });
          })
          .catch(() => undefined);
      },
      { defer: true },
    ),
  );
  onCleanup(() => dispatch({ type: "close" }));

  const save = async () => {
    const state = drawer();
    if (state.kind !== "open" || !canSave(state)) return;
    const { attempt, id } = state;
    dispatch({ type: "save", attempt });
    try {
      const updated = await api().setStatus(id, buildStatusRequest(status(), reason().trim() || undefined, untilTimestamp(until())));
      props.onSaved?.(updated);
      toast.success(`Status set to ${STATUS_TEXT[updated.status] ?? updated.status}.`);
      if (isCurrent(attempt)) setDetail(updated);
      dispatch({ type: "saved", attempt, events: updated.events });
    } catch (error) {
      const field = error instanceof RequestError && error.status === 400 ? error.body.error.fields?.[0]?.path : undefined;
      dispatch({ type: "save-failed", attempt, message: messageOf(error), field });
    }
  };

  /** Sets the finding to `next` (Ignore, Close, or back to open) and saves it. */
  const apply = async (next: string) => {
    setStatus(next);
    setReason("");
    setUntil("");
    await save();
  };

  const location = () => findingLocation(props.finding);
  const currentStatus = () => detail()?.status ?? props.finding.status;
  const view = () => detailsView(detail()?.details);
  const vuln = () => isVulnFinding(props.finding, detail()?.details);
  const basic = () => (detail()?.details as { vuln_source?: unknown } | undefined)?.vuln_source === "basic";
  const rejected = () => {
    const state = drawer();
    return state.kind === "open" && state.save.kind === "rejected" ? state.save : undefined;
  };
  const history = () => {
    const state = drawer();
    return state.kind === "open" ? state.history : { kind: "loading" as const };
  };
  type Fact = { label: string; value: string | number; mono?: boolean; title?: string };
  const facts = (): Fact[] => {
    const f = props.finding;
    const first = formatWhen(f.firstSeen);
    const last = formatWhen(f.lastSeen);
    const rows: Fact[] = [
      { label: "Rule", value: f.ruleId, mono: true },
      { label: "Type", value: typeLabel(f.type, f.category) },
      { label: "Project", value: projectLabel(f.assetId), title: f.assetId },
      { label: "Source", value: humanize(f.source) },
      { label: "Found", value: f.occurrences === 1 ? "1 time" : `${f.occurrences} times` },
    ];
    // One line when the finding was seen once; two when it has been seen again later.
    if (first === last) rows.push({ label: "Seen", value: first, title: f.lastSeen });
    else rows.push({ label: "First seen", value: first, title: f.firstSeen }, { label: "Last seen", value: last, title: f.lastSeen });
    if (f.riskScore !== undefined) rows.push({ label: "Risk score", value: f.riskScore });
    return rows;
  };
  return (
    <div data-slot="dock-finding" class="flex min-h-full flex-1 flex-col text-[13px]">
      <header class="flex flex-col gap-2 px-4 pt-4 pb-3">
        <h2 class="m-0 text-[15px] font-semibold leading-5 text-foreground">{props.finding.title}</h2>
        <div class="flex gap-2">
          <Show when={!basic()}>
            <Badge variant={SEVERITY_VARIANT[props.finding.severity]} data-badge="severity" data-severity={props.finding.severity}>
              {severityLabel(props.finding.severity)}
            </Badge>
          </Show>
          <Badge variant="outline" data-badge="status" data-status={currentStatus()}>
            {STATUS_TEXT[currentStatus()] ?? currentStatus()}
          </Badge>
        </div>
      </header>
      <Show when={vuln()}>
        <FindingCard finding={props.finding} details={detail()?.details} fix={props.fixEnv} />
      </Show>
      <Show when={!vuln() && props.finding.description.trim()}>
        <p data-slot="description" class="m-0 px-4 pb-4 leading-5 text-foreground">
          {props.finding.description}
        </p>
      </Show>
      <Show when={view().remediation}>
        {(text) => (
          <section data-region="remediation" aria-label="How to fix" class={SECTION}>
            <h3 class={SECTION_TITLE}>How to fix</h3>
            <p class="m-0 whitespace-pre-wrap leading-5 text-foreground">{text()}</p>
          </section>
        )}
      </Show>
      <section data-region="evidence" aria-label="Evidence" class={SECTION}>
        <h3 class={SECTION_TITLE}>Evidence{props.finding.evidence.length > 1 ? ` (${props.finding.evidence.length})` : ""}</h3>
        <Show when={props.finding.evidence.length > 0} fallback={<p class="m-0 text-muted-foreground">No evidence recorded.</p>}>
          <ul class="m-0 flex list-none flex-col gap-3 p-0">
            <For each={props.finding.evidence}>
              {(item) => (
                <li class="flex flex-col gap-1.5">
                  <div class="flex items-center gap-2">
                    {/* A file is the common case; only other kinds need naming. */}
                    <Show when={item.kind !== "file"}>
                      <Badge variant="outline" data-cell="kind">
                        {item.kind}
                      </Badge>
                    </Show>
                    <Show
                      when={item === location() && props.onOpenFile}
                      fallback={<code class="break-all font-mono text-[12px]">{fileHref(item.ref, item.line)}</code>}
                    >
                      <button
                        type="button"
                        data-action="open-file"
                        class="break-all rounded-md text-left font-mono text-[12px] text-foreground underline decoration-hairline-strong underline-offset-2 hover:decoration-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                        onClick={() => props.onOpenFile?.()}
                      >
                        {fileHref(item.ref, item.line)}
                      </button>
                    </Show>
                  </div>
                  <Show when={item.excerpt?.trim()}>
                    <pre class="m-0 overflow-auto rounded-md border border-hairline bg-layer-1 p-2 font-mono text-[12px] leading-5">{item.excerpt}</pre>
                  </Show>
                </li>
              )}
            </For>
          </ul>
        </Show>
      </section>
      <Show when={detail()?.verificationState || detail()?.aiAssessment}>
        <section data-region="verification" aria-label="Verification" class={SECTION}>
          <h3 class={SECTION_TITLE}>Verification</h3>
          <Show when={detail()?.verificationState}>
            {(state) => (
              <p class="m-0" data-slot="verification-state">
                State: {state()}
              </p>
            )}
          </Show>
          <Show when={detail()?.aiAssessment}>
            {(ai) => (
              <div data-slot="ai-assessment" class="flex flex-col gap-1">
                <h3 class="m-0 text-[13px] font-semibold">AI assessment</h3>
                <p class="m-0 text-muted-foreground">{ai().label}</p>
                <p class="m-0">Verdict: {ai().verdict}</p>
                <p class="m-0">Reason: {ai().reason}</p>
              </div>
            )}
          </Show>
        </section>
      </Show>
      <Show when={view().cves.length > 0}>
        <section data-region="cve" aria-label="CVE" class={SECTION}>
          <h3 class={SECTION_TITLE}>CVE</h3>
          <ul class="m-0 flex list-none flex-wrap gap-2 p-0">
            <For each={view().cves}>
              {(id) => (
                <li>
                  <Badge variant="outline">{id}</Badge>
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
      <Show when={view().cwes.length > 0}>
        <section data-region="cwe" aria-label="CWE" class={SECTION}>
          <h3 class={SECTION_TITLE}>CWE</h3>
          <ul class="m-0 flex list-none flex-wrap gap-2 p-0">
            <For each={view().cwes}>
              {(id) => (
                <li>
                  <Badge variant="outline">{id}</Badge>
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
      <Show when={view().references.length > 0}>
        <section data-region="references" aria-label="References" class={SECTION}>
          <h3 class={SECTION_TITLE}>References</h3>
          <ul class="m-0 flex list-none flex-col gap-1.5 p-0">
            <For each={view().references}>
              {(ref) => (
                <li class="break-all">
                  {ref.kind === "link" ? (
                    <a href={ref.href} target="_blank" rel="noopener noreferrer" class="underline">
                      {ref.text}
                    </a>
                  ) : (
                    <span>{ref.text}</span>
                  )}
                </li>
              )}
            </For>
          </ul>
        </section>
      </Show>
      <section class={SECTION} aria-label="Details">
        <h3 class={SECTION_TITLE}>Details</h3>
        <dl data-region="facts" class="m-0 flex flex-col gap-1.5">
          <For each={facts()}>
            {(row) => (
              <div class="grid grid-cols-[84px_minmax(0,1fr)] items-baseline gap-3 leading-5">
                <dt class="text-[12px] text-muted-foreground">{row.label}</dt>
                <dd title={row.title} class={`m-0 min-w-0 break-words ${row.mono ? "font-mono text-[12px]" : ""}`}>
                  {row.value}
                </dd>
              </div>
            )}
          </For>
        </dl>
      </section>
      <section data-region="history" aria-label="Status history" class={SECTION}>
        <h3 class={SECTION_TITLE}>History</h3>
        {(() => {
          const h = history();
          if (h.kind === "loading") return <p class="m-0 text-muted-foreground">Loading history…</p>;
          if (h.kind === "failed") return <p role="alert" class="m-0 text-danger">{h.message}</p>;
          if (h.events.length === 0) return <p class="m-0 text-muted-foreground">No status changes yet.</p>;
          return (
            <ul class="m-0 flex list-none flex-col gap-3 p-0">
              <For each={h.events}>
                {(event) => (
                  <li data-slot="history-event" class="flex flex-col gap-0.5 leading-5">
                    <span class="text-foreground">
                      {event.prevStatus ? (STATUS_TEXT[event.prevStatus] ?? event.prevStatus) : "New"} →{" "}
                      {STATUS_TEXT[event.newStatus] ?? event.newStatus}
                    </span>
                    <span title={event.at} class="text-[12px] text-muted-foreground">
                      {humanize(event.actor)} · {formatWhen(event.at)}
                    </span>
                    <Show when={event.reason}>
                      <span class="text-muted-foreground">{event.reason}</span>
                    </Show>
                  </li>
                )}
              </For>
            </ul>
          );
        })()}
      </section>
      <div
        data-slot="dock-actions"
        role="group"
        aria-label="Finding actions"
        class="sticky bottom-0 mt-auto flex flex-col gap-1 border-t border-hairline bg-background px-4 py-3"
      >
        <div class="flex items-center gap-1.5">
          <Button
            size="sm"
            variant="secondary"
            data-action="fix"
            class="min-w-36 flex-1 bg-foreground font-medium text-background hover:bg-foreground/90"
            disabled={!props.onFix || props.fixing}
            aria-busy={props.fixing ? "true" : undefined}
            onClick={() => props.onFix?.()}
          >
            {props.fixing ? "Starting…" : "Fix"}
          </Button>
          <Button
            size="sm"
            variant="outline"
            data-action="ignore"
            aria-pressed={currentStatus() === "ignored"}
            title={currentStatus() === "ignored" ? "Reopen" : undefined}
            disabled={!canSave(drawer())}
            class="aria-pressed:bg-hover"
            onClick={() => void apply(currentStatus() === "ignored" ? "open" : "ignored")}
          >
            {currentStatus() === "ignored" ? "Ignored" : "Ignore"}
          </Button>
          <Button
            size="sm"
            variant="outline"
            data-action="close"
            aria-pressed={currentStatus() === "resolved"}
            title={currentStatus() === "resolved" ? "Reopen" : undefined}
            disabled={!canSave(drawer())}
            class="aria-pressed:bg-hover"
            onClick={() => void apply(currentStatus() === "resolved" ? "open" : "resolved")}
          >
            {currentStatus() === "resolved" ? "Closed" : "Close"}
          </Button>
          <Button
            size="sm"
            variant="outline"
            data-action="complete"
            aria-pressed={currentStatus() === "completed"}
            title={currentStatus() === "completed" ? "Reopen" : undefined}
            disabled={!canSave(drawer())}
            class="aria-pressed:bg-hover"
            onClick={() => void apply(currentStatus() === "completed" ? "open" : "completed")}
          >
            {currentStatus() === "completed" ? "Completed" : "Complete"}
          </Button>
        </div>
        <Show when={rejected()}>
          {(r) => (
            <p role="alert" data-slot="status-error" class="m-0 text-[12px] text-danger">
              {r().message}
            </p>
          )}
        </Show>
      </div>
    </div>
  );
}
let fallbackApi: FindingsApi | undefined;
