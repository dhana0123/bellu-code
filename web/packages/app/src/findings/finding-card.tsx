import { createSignal, For, Show } from "solid-js";
import { Button } from "@bellucode/ui";
import { formatAge } from "../lib/cache-age";
import { findingCardView } from "./finding-card-logic";
import { useFixEnv } from "./fix-env";
import { launchFix, type FixEnv } from "./fix-launcher";
import type { Finding } from "./model";

export const FIX_FAILED_TEXT = "Could not start the fix. Try again.";

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** True for findings the card describes: a vulnerability category or type, or a `vuln_source` in the details. */
export function isVulnFinding(finding: Pick<Finding, "category" | "type">, details?: unknown): boolean {
  if (isRecord(details) && details.vuln_source !== undefined && details.vuln_source !== null) return true;
  return finding.category === "vuln" || finding.type === "vuln";
}

/**
 * The cache age line ("Updated 3h ago") for a cached result, or undefined. Only shown when `from_cache` is true and
 * `fetched_at` (an RFC 3339 string or epoch milliseconds) is valid.
 */
export function cacheAgeLine(details: unknown, now: number = Date.now()): string | undefined {
  if (!isRecord(details) || details.from_cache !== true) return undefined;
  const at = details.fetched_at;
  const ms = typeof at === "number" ? at : typeof at === "string" ? Date.parse(at) : Number.NaN;
  if (!Number.isFinite(ms)) return undefined;
  return formatAge(Math.max(0, (now - ms) / 1000));
}

const ROW = "m-0 text-[13px] leading-5";
const LABEL = "m-0 text-[12px] font-medium text-muted-foreground";

/**
 * Plain-language card for a vulnerability finding: what it is, the risk and the fix, always visible, with the CVE
 * and score details collapsed. Severity is never shown for basic findings (the view model gives "Unrated").
 *
 * The Fix button runs `launchFix`, which resolves once the fix session was started (true) or could not be (false).
 * That settlement is when the upgrade "ends": the button is disabled until then, and on a failed launch it is
 * enabled again with an error message.
 */
export function FindingCard(props: { finding: Finding; details?: unknown; fix?: FixEnv }) {
  const env = props.fix ?? useFixEnv();
  const view = () => findingCardView(props.finding, props.details);
  const age = () => cacheAgeLine(props.details);
  const [open, setOpen] = createSignal(false);
  const [running, setRunning] = createSignal(false);
  const [error, setError] = createSignal<string | undefined>();
  const fix = async () => {
    if (running()) return;
    setRunning(true);
    setError(undefined);
    try {
      const started = await launchFix(env, props.finding, props.details);
      if (!started) setError(FIX_FAILED_TEXT);
    } catch {
      setError(FIX_FAILED_TEXT);
    } finally {
      setRunning(false);
    }
  };
  return (
    <section data-region="finding-card" aria-label="Finding summary" class="flex flex-col gap-3 border-t border-hairline px-4 py-3">
      <div class="flex flex-col gap-0.5">
        <h3 class={LABEL}>What</h3>
        <p data-slot="card-what" class={ROW}>
          {view().description}
        </p>
      </div>
      <div class="flex flex-col gap-0.5">
        <h3 class={LABEL}>Risk</h3>
        <p data-slot="card-risk" class={ROW}>
          <span class="font-medium">{view().risk.rating}</span>
          {" · "}
          {view().risk.reason}
        </p>
      </div>
      <div class="flex flex-col gap-1">
        <h3 class={LABEL}>Fix</h3>
        <div class="flex items-center gap-2">
          <p data-slot="card-fix" class={ROW}>
            {view().fix.text}
          </p>
          <Show when={view().fix.canFix}>
            <Button
              size="sm"
              variant="outline"
              data-action="card-fix"
              disabled={running()}
              aria-busy={running() ? "true" : undefined}
              onClick={() => void fix()}
            >
              {running() ? "Fixing…" : "Fix"}
            </Button>
          </Show>
        </div>
        <Show when={error()}>
          {(message) => (
            <p role="alert" data-slot="card-fix-error" class="m-0 text-[12px] text-danger">
              {message()}
            </p>
          )}
        </Show>
      </div>
      <Show when={view().sourceLabel}>
        <p data-slot="card-source" class="m-0 text-[12px] text-muted-foreground">
          {view().sourceLabel}
        </p>
      </Show>
      <Show when={age()}>
        {(line) => (
          <p data-slot="card-cache-age" class="m-0 text-[12px] text-muted-foreground">
            {line()}
          </p>
        )}
      </Show>
      <Show when={view().hasDetails}>
        <div class="flex flex-col gap-2">
          <button
            type="button"
            data-action="card-details"
            aria-expanded={open()}
            class="w-fit rounded-md text-[12px] font-medium text-muted-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            onClick={() => setOpen(!open())}
          >
            {open() ? "Hide details" : "Show details"}
          </button>
          <Show when={open()}>
            <dl data-slot="card-details" class="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[13px]">
              <Show when={view().details.cves.length > 0}>
                <dt class="text-muted-foreground">CVE</dt>
                <dd class="m-0 flex flex-wrap gap-x-2 break-words">
                  <For each={view().details.cves}>{(id) => <span>{id}</span>}</For>
                </dd>
              </Show>
              <Show when={view().details.cvss}>
                {(value) => (
                  <>
                    <dt class="text-muted-foreground">CVSS</dt>
                    <dd class="m-0 break-all">
                      {value()}
                      <Show when={view().details.cvssVector}>{(vector) => <span class="text-muted-foreground"> ({vector()})</span>}</Show>
                    </dd>
                  </>
                )}
              </Show>
              <Show when={view().details.epss}>
                {(value) => (
                  <>
                    <dt class="text-muted-foreground">EPSS</dt>
                    <dd class="m-0">{value()}</dd>
                  </>
                )}
              </Show>
            </dl>
          </Show>
        </div>
      </Show>
    </section>
  );
}
