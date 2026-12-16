import { For, Show } from "solid-js";
import { Button } from "@bellucode/ui";
import { severityLabel } from "./summary";
import type { Finding } from "./store";

const STATUS_TEXT: Record<string, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
};

export function FindingsList(props: {
  rows: readonly Finding[];
  hiddenInfo: number;
  loading: boolean;
  /** No rows and no filters: the workspace has no findings. */
  firstRun: boolean;
  hasMore: boolean;
  truncated: boolean;
  selected?: string;
  onOpen: (finding: Finding) => void;
  onMore: () => void;
}) {
  return (
    <div data-slot="findings-list">
      <Show
        when={props.rows.length > 0}
        fallback={
          <p data-slot="empty">
            {props.loading
              ? "Loading findings…"
              : props.firstRun
                ? "No findings yet. Run a scan to find issues."
                : "No findings match the filters."}
          </p>
        }
      >
        <ul style={{ "list-style": "none", padding: "0", margin: "0" }}>
          <For each={props.rows}>
            {(finding) => (
              <li data-finding={finding.id} data-selected={props.selected === finding.id ? "true" : undefined}>
                <button
                  type="button"
                  aria-pressed={props.selected === finding.id}
                  onClick={() => props.onOpen(finding)}
                  style={{ display: "flex", gap: "8px", width: "100%", "text-align": "left" }}
                >
                  <span data-badge="severity" data-severity={finding.severity}>
                    {severityLabel(finding.severity)}
                  </span>
                  <span data-badge="status" data-status={finding.status}>
                    {STATUS_TEXT[finding.status] ?? finding.status}
                  </span>
                  <span data-slot="title" style={{ flex: "1 1 auto" }}>
                    {finding.title}
                  </span>
                  <span data-slot="asset">{finding.assetId}</span>
                </button>
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show when={props.hiddenInfo > 0}>
        <p data-slot="hidden-info">{props.hiddenInfo} info findings hidden. Choose Info to show them.</p>
      </Show>
      <Show when={props.truncated}>
        <p data-slot="truncated">The server stopped early, so the list is incomplete.</p>
      </Show>
      <Show when={props.hasMore}>
        <Button disabled={props.loading} onClick={props.onMore}>
          {props.loading ? "Loading…" : "Load more"}
        </Button>
      </Show>
    </div>
  );
}
