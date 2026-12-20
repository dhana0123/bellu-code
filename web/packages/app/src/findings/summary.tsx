import { For } from "solid-js";
import { Card, CardContent, cn } from "@bellucode/ui";
import { SEVERITIES, type Finding, type Severity } from "./store";

const LABELS: Record<Severity, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};

/** Rows per severity, over the rows the filters left (info rows included). */
export function severityCounts(rows: readonly Finding[]): Record<Severity, number> {
  const counts: Record<Severity, number> = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
  for (const row of rows) counts[row.severity] += 1;
  return counts;
}

export const severityLabel = (severity: Severity) => LABELS[severity];

const TONE: Record<Severity, string> = {
  critical: "text-sev-critical",
  high: "text-sev-high",
  medium: "text-sev-medium",
  low: "text-sev-low",
  info: "text-sev-info",
};
/** Five severity cards; each toggles the severity filter. */
export function Summary(props: {
  severity: Severity | "all";
  counts: Record<Severity, number>;
  /** More rows exist on the server, so each count is a lower bound. */
  more: boolean;
  onSeverity: (severity: Severity) => void;
}) {
  return (
    <ul data-slot="severity-strip" aria-label="Findings by severity" class="m-0 grid list-none grid-cols-2 gap-3 p-0 sm:grid-cols-5">
      <For each={SEVERITIES}>
        {(severity) => (
          <li>
            <button
              type="button"
              data-severity={severity}
              aria-pressed={props.severity === severity}
              onClick={() => props.onSeverity(severity)}
              class="w-full rounded-lg text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <Card class={cn("transition-colors hover:bg-muted/50", props.severity === severity && "ring-2 ring-ring")}>
                <CardContent class="flex flex-col gap-1 p-4">
                  <strong
                    class={cn("text-2xl font-semibold", TONE[severity])}
                    data-partial={props.more ? "true" : undefined}
                    title={props.more ? "More findings exist on the server; this count is partial" : undefined}
                  >
                    {props.counts[severity].toLocaleString()}
                    {props.more ? "+" : ""}
                    {props.more && <span class="sr-only"> or more</span>}
                  </strong>
                  <span class="text-sm text-muted-foreground">{LABELS[severity]}</span>
                </CardContent>
              </Card>
            </button>
          </li>
        )}
      </For>
    </ul>
  );
}
