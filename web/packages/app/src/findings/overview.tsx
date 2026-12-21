import { HoverCard, HoverCardContent, HoverCardTrigger, cn } from "@bellucode/ui";
import { ChartPie } from "lucide-solid";
import { For, Show } from "solid-js";
import { ProjectIcon } from "../projects/project-icon";
import { SEVERITY_LABEL } from "./groups";
import { SIGNAL_DOT } from "./list";
import type { ProjectOption } from "./project-options";
import { SEVERITIES, type Finding, type Severity } from "./store";

export type SeverityCounts = Record<Severity, number>;

const empty = (): SeverityCounts => ({ critical: 0, high: 0, medium: 0, low: 0, info: 0 });

export interface ProjectCount {
  /** The asset id the findings belong to. */
  assetId: string;
  /** The project's name, or the asset id when no project matches. */
  name: string;
  option?: ProjectOption;
  total: number;
  counts: SeverityCounts;
}

export interface Overview {
  total: number;
  counts: SeverityCounts;
  /** Projects with findings, most findings first. */
  projects: ProjectCount[];
}

/** Totals by severity and by project for the given rows. */
export function overviewOf(rows: readonly Finding[], options: readonly ProjectOption[]): Overview {
  const counts = empty();
  const byAsset = new Map<string, ProjectCount>();
  for (const row of rows) {
    if (row.severity in counts) counts[row.severity] += 1;
    let entry = byAsset.get(row.assetId);
    if (!entry) {
      const option = options.find((o) => o.assetId === row.assetId);
      entry = { assetId: row.assetId, name: option?.name ?? (row.assetId || "Unknown project"), option, total: 0, counts: empty() };
      byAsset.set(row.assetId, entry);
    }
    entry.total += 1;
    if (row.severity in entry.counts) entry.counts[row.severity] += 1;
  }
  const projects = [...byAsset.values()].sort((a, b) => b.total - a.total || a.name.localeCompare(b.name));
  return { total: rows.length, counts, projects };
}

const SIGNAL_FILL: Record<Severity, string> = {
  critical: "fill-signal-critical",
  high: "fill-signal-high",
  medium: "fill-signal-medium",
  low: "fill-signal-low",
  info: "fill-signal-info",
};

/** Start and width (percent) of each severity's part of a bar, in severity order; parts with no rows are left out. */
export function barParts(counts: SeverityCounts, total: number): { severity: Severity; x: number; width: number }[] {
  if (total <= 0) return [];
  const parts: { severity: Severity; x: number; width: number }[] = [];
  let x = 0;
  for (const severity of SEVERITIES) {
    if (counts[severity] <= 0) continue;
    const width = (counts[severity] / total) * 100;
    parts.push({ severity, x, width });
    x += width;
  }
  return parts;
}

/** A thin bar split by severity, each part as wide as its share. Drawn as SVG so widths need no inline style. */
export function SeverityBar(props: { counts: SeverityCounts; total: number; class?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 100 2" preserveAspectRatio="none" class={cn("block h-1.5 w-full overflow-hidden rounded-full", props.class)}>
      <rect x="0" y="0" width="100" height="2" class="fill-layer-3" />
      <For each={barParts(props.counts, props.total)}>
        {(part) => <rect x={part.x} y="0" width={part.width} height="2" class={SIGNAL_FILL[part.severity]} data-part={part.severity} />}
      </For>
    </svg>
  );
}

/** Toolbar icon; hovering or focusing it shows the totals by severity and by project. */
export function OverviewCard(props: { rows: readonly Finding[]; options: readonly ProjectOption[]; class?: string }) {
  const data = () => overviewOf(props.rows, props.options);
  return (
    <HoverCard placement="bottom-end">
      <HoverCardTrigger
        as="button"
        type="button"
        aria-label={`Overview, ${data().total} findings`}
        class={props.class}
      >
        <ChartPie size={14} />
      </HoverCardTrigger>
      <HoverCardContent aria-label="Findings overview" class="w-72 p-0">
        <div data-slot="overview" class="flex flex-col text-[13px]">
          <div class="flex items-baseline justify-between px-3 pt-3 pb-2">
            <span class="text-[12px] font-medium text-muted-foreground">Overview</span>
            <span data-slot="overview-total" class="text-[15px] font-semibold tabular-nums text-foreground">
              {data().total}
            </span>
          </div>
          <SeverityBar counts={data().counts} total={data().total} class="mx-3 mb-2 w-auto" />
          <ul aria-label="By severity" class="m-0 flex list-none flex-col px-1 pb-1">
            <For each={SEVERITIES}>
              {(severity) => (
                <li data-overview-severity={severity} class="flex h-7 items-center gap-2 rounded-md px-2">
                  <span aria-hidden="true" class={cn("size-2 shrink-0 rounded-full", SIGNAL_DOT[severity])} />
                  <span class="flex-1 text-foreground">{SEVERITY_LABEL[severity]}</span>
                  <span class="tabular-nums text-muted-foreground">{data().counts[severity]}</span>
                </li>
              )}
            </For>
          </ul>
          <Show when={data().projects.length > 0}>
            <div class="border-t border-hairline px-1 py-1">
              <div class="flex h-7 items-center px-2 text-[12px] text-muted-foreground">By project</div>
              <ul aria-label="By project" class="m-0 flex max-h-56 list-none flex-col overflow-y-auto p-0">
                <For each={data().projects}>
                  {(project) => (
                    <li data-overview-project={project.assetId} class="flex flex-col gap-1 rounded-md px-2 py-1.5">
                      <span class="flex items-center gap-2">
                        <Show when={project.option}>
                          {(option) => <ProjectIcon hue={option().hue} name={option().name} size={14} class="shrink-0" />}
                        </Show>
                        <span class="min-w-0 flex-1 truncate text-foreground" title={project.name}>
                          {project.name}
                        </span>
                        <span class="tabular-nums text-muted-foreground">{project.total}</span>
                      </span>
                      <SeverityBar counts={project.counts} total={project.total} />
                    </li>
                  )}
                </For>
              </ul>
            </div>
          </Show>
        </div>
      </HoverCardContent>
    </HoverCard>
  );
}
