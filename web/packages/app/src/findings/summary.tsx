import { For } from "solid-js";
import { SEVERITIES, type Severity } from "./store";

const LABELS: Record<Severity, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};

export const severityLabel = (severity: Severity) => LABELS[severity];

/** Strip of severity counts; each chip toggles the severity filter. */
export function Summary(props: {
  severity: Severity | "all";
  counts: Record<Severity, number>;
  /** More rows exist on the server, so each count is a lower bound. */
  more: boolean;
  onSeverity: (severity: Severity) => void;
}) {
  return (
    <ul data-slot="severity-strip" aria-label="Findings by severity" style={{ display: "flex", gap: "8px", "list-style": "none", padding: "0", margin: "0" }}>
      <For each={SEVERITIES}>
        {(severity) => (
          <li>
            <button
              type="button"
              data-severity={severity}
              aria-pressed={props.severity === severity}
              onClick={() => props.onSeverity(severity)}
            >
              <strong>
                {props.counts[severity].toLocaleString()}
                {props.more ? "+" : ""}
              </strong>{" "}
              <span>{LABELS[severity]}</span>
            </button>
          </li>
        )}
      </For>
    </ul>
  );
}
