import { For, Show } from "solid-js";
import {
  Badge,
  Button,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  type BadgeVariant,
} from "@bellucode/ui";
import { severityLabel } from "./summary";
import type { Finding, Severity } from "./store";
const STATUS_TEXT: Record<string, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
};
const SEVERITY_VARIANT: Record<Severity, BadgeVariant> = {
  critical: "sev-critical",
  high: "sev-high",
  medium: "sev-medium",
  low: "sev-low",
  info: "sev-info",
};
/** Where the finding is: the first file or package evidence, else the project. */
function location(finding: Finding): string {
  const entry = finding.evidence.find((e) => e.kind === "file") ?? finding.evidence[0];
  if (!entry) return finding.assetId;
  return entry.line ? `${entry.ref}:${entry.line}` : entry.ref;
}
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
    <div data-slot="findings-list" class="flex flex-col gap-3">
      <Show
        when={props.rows.length > 0}
        fallback={
          <Show
            when={props.loading}
            fallback={
              <p data-slot="empty" class="py-8 text-center text-sm text-muted-foreground">
                {props.firstRun ? "No findings yet. Run a scan to find issues." : "No findings match the filters."}
              </p>
            }
          >
            <div data-slot="skeleton" role="status" aria-label="Loading findings" class="flex flex-col gap-2">
              <For each={[0, 1, 2, 3, 4]}>{() => <Skeleton class="h-9 w-full" />}</For>
            </div>
          </Show>
        }
      >
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Severity</TableHead>
              <TableHead>Title</TableHead>
              <TableHead>Location</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <For each={props.rows}>
              {(finding) => (
                <TableRow
                  data-finding={finding.id}
                  data-selected={props.selected === finding.id ? "true" : undefined}
                  data-state={props.selected === finding.id ? "selected" : undefined}
                  tabindex={0}
                  aria-selected={props.selected === finding.id}
                  class="animate-in fade-in-0 cursor-pointer duration-150"
                  onClick={() => props.onOpen(finding)}
                  onKeyDown={(e: KeyboardEvent) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      props.onOpen(finding);
                    }
                  }}
                >
                  <TableCell>
                    <Badge variant={SEVERITY_VARIANT[finding.severity]} data-badge="severity" data-severity={finding.severity}>
                      {severityLabel(finding.severity)}
                    </Badge>
                  </TableCell>
                  <TableCell class="font-medium" data-slot="title">
                    {finding.title}
                  </TableCell>
                  <TableCell class="max-w-64 truncate font-mono text-xs text-muted-foreground" data-slot="asset">
                    {location(finding)}
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline" data-badge="status" data-status={finding.status}>
                      {STATUS_TEXT[finding.status] ?? finding.status}
                    </Badge>
                  </TableCell>
                </TableRow>
              )}
            </For>
          </TableBody>
        </Table>
      </Show>
      <Show when={props.hiddenInfo > 0}>
        <p data-slot="hidden-info" class="text-sm text-muted-foreground">
          {props.hiddenInfo} info findings hidden. Choose Info to show them.
        </p>
      </Show>
      <Show when={props.truncated}>
        <p data-slot="truncated" class="text-sm text-muted-foreground">The server stopped early, so the list is incomplete.</p>
      </Show>
      <Show when={props.hasMore}>
        <Button disabled={props.loading} onClick={props.onMore}>
          {props.loading ? "Loading…" : "Load more"}
        </Button>
      </Show>
    </div>
  );
}
