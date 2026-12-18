import { For } from "solid-js";
import { Card, CardContent, cn } from "@bellucode/ui";
import { SEVERITIES, type Severity } from "./store";

const LABELS: Record<Severity, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};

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
                  <strong class={cn("text-2xl font-semibold", TONE[severity])}>
                    {props.counts[severity].toLocaleString()}
                    {props.more ? "+" : ""}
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
