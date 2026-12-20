import { For, Show, type JSX } from "solid-js";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Input,
  Popover,
  PopoverContent,
  PopoverTrigger,
  cn,
} from "@bellucode/ui";
import { Ellipsis, ListFilter, Search, SlidersHorizontal } from "lucide-solid";
import { SEVERITY_LABEL, STATUS_LABEL, type GroupBy } from "./groups";
import { OverviewCard } from "./overview";
import { ProjectSwitcher } from "./project-switcher";
import type { ProjectOption } from "./project-options";
import { SEVERITIES, STATUSES, type Filters, type Finding, type SortKey } from "./store";

const KNOWN_LOGOS = [
  "alpine", "cocoapods", "dart", "debian", "docker", "elixir", "github", "go", "gradle", "haskell",
  "maven", "npm", "nuget", "packagist", "pypi", "r", "redhat", "rubygems", "rust", "swift",
] as const;
/** Ecosystem names that are not the logo name (purl `golang` is the Go logo, `cargo` the Rust one). */
const LOGO_ALIASES: Record<string, string> = { golang: "go", cargo: "rust", gem: "rubygems", composer: "packagist" };

export function ecosystemLogo(key: string): string | undefined {
  const name = LOGO_ALIASES[key] ?? key;
  return (KNOWN_LOGOS as readonly string[]).includes(name) ? name : undefined;
}

const GROUPS: { value: GroupBy; label: string }[] = [
  { value: "status", label: "Status" },
  { value: "severity", label: "Severity" },
  { value: "none", label: "No grouping" },
];
const SORTS: { value: SortKey | ""; label: string }[] = [
  { value: "", label: "Last seen" },
  { value: "-first_seen", label: "First seen" },
  { value: "-severity", label: "Severity" },
  { value: "-risk_score", label: "Risk score" },
];

const ICON_BUTTON =
  "inline-flex size-7 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[active=true]:text-foreground";
const SECTION = "px-1 pb-1 text-[11px] font-medium uppercase tracking-wide text-muted-foreground";

/** A row of small toggle buttons; `aria-pressed` marks the chosen one. */
function Choices<T extends string>(props: {
  label: string;
  value: T;
  items: readonly { value: T; label: string; icon?: JSX.Element }[];
  onChange: (value: T) => void;
}) {
  return (
    <div role="group" aria-label={props.label} class="flex flex-col gap-1">
      <span class={SECTION}>{props.label}</span>
      <div class="flex flex-wrap gap-1">
        <For each={props.items}>
          {(item) => (
            <button
              type="button"
              aria-pressed={props.value === item.value}
              onClick={() => props.onChange(item.value)}
              class={cn(
                "inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[12px] transition-colors duration-120",
                props.value === item.value
                  ? "border-ring bg-selected text-foreground"
                  : "border-hairline text-muted-foreground hover:bg-hover hover:text-foreground",
              )}
            >
              {item.icon}
              {item.label}
            </button>
          )}
        </For>
      </div>
    </div>
  );
}

/** Number of filters set in the Filter panel, for the badge on its button. */
export function panelFilterCount(filters: Filters): number {
  return [filters.severity !== "all", filters.status !== "all", filters.purl !== "", filters.ecosystem !== ""].filter(Boolean).length;
}

export function Toolbar(props: {
  filters: Filters;
  options: readonly ProjectOption[];
  ecosystems: { key: string; count: number }[];
  /** Findings listed now, shown on the project switcher. */
  total: number;
  /** Rows the overview card counts (the filtered rows, info included). */
  overview: readonly Finding[];
  groupBy: GroupBy;
  loading: boolean;
  onChange: (patch: Partial<Filters>) => void;
  onGroupBy: (value: GroupBy) => void;
  onRefresh: () => void;
}) {
  const active = () => panelFilterCount(props.filters);
  return (
    <div data-slot="toolbar" role="toolbar" aria-label="Findings filters" class="flex h-11 items-center gap-2 border-b border-hairline px-3">
      <ProjectSwitcher
        asset={props.filters.asset}
        options={props.options}
        count={props.total}
        onSelect={(asset) => props.onChange({ asset })}
      />
      <span class="flex-1" />
      <label class="flex h-7 w-48 items-center gap-1.5 rounded-md border border-hairline bg-layer-1 px-2 focus-within:ring-2 focus-within:ring-ring">
        <Search size={13} class="shrink-0 text-icon-muted" />
        <Input
          type="search"
          aria-label="Search findings"
          placeholder="Search"
          class="h-6 border-0 bg-transparent px-0 text-[12px] shadow-none focus-visible:ring-0"
          value={props.filters.search}
          onInput={(e) => props.onChange({ search: e.currentTarget.value })}
        />
      </label>
      <OverviewCard rows={props.overview} options={props.options} class={ICON_BUTTON} />
      <Popover>
        <PopoverTrigger aria-label="Filter" data-active={active() > 0 ? "true" : undefined} class={cn(ICON_BUTTON, "relative")}>
          <ListFilter size={14} />
          <Show when={active() > 0}>
            <span class="absolute -right-0.5 -top-0.5 flex size-3.5 items-center justify-center rounded-full bg-primary text-[9px] font-semibold text-primary-foreground">
              {active()}
            </span>
          </Show>
        </PopoverTrigger>
        <PopoverContent class="flex w-80 flex-col gap-3 p-3">
          <Choices
            label="Severity"
            value={props.filters.severity}
            items={[{ value: "all" as const, label: "All" }, ...SEVERITIES.map((s) => ({ value: s, label: SEVERITY_LABEL[s] }))]}
            onChange={(severity) => props.onChange({ severity })}
          />
          <Choices
            label="Status"
            value={props.filters.status}
            items={[{ value: "all" as const, label: "All" }, ...STATUSES.map((s) => ({ value: s, label: STATUS_LABEL[s] }))]}
            onChange={(status) => props.onChange({ status })}
          />
          <Show when={props.ecosystems.length > 0}>
            <div role="group" aria-label="Ecosystem" data-slot="ecosystems" class="flex flex-col gap-1">
              <span class={SECTION}>Ecosystem</span>
              <div class="flex flex-wrap gap-1">
                <For each={props.ecosystems}>
                  {(eco) => (
                    <button
                      type="button"
                      data-ecosystem={eco.key}
                      aria-pressed={props.filters.ecosystem === eco.key}
                      onClick={() => props.onChange({ ecosystem: props.filters.ecosystem === eco.key ? "" : eco.key })}
                      class={cn(
                        "inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[12px] transition-colors duration-120",
                        props.filters.ecosystem === eco.key
                          ? "border-ring bg-selected text-foreground"
                          : "border-hairline text-muted-foreground hover:bg-hover hover:text-foreground",
                      )}
                    >
                      <Show when={ecosystemLogo(eco.key)}>
                        {(logo) => <Icon name={`ecosystem:${logo()}` as "ecosystem:npm"} size={13} />}
                      </Show>
                      {eco.key} ({eco.count})
                    </button>
                  )}
                </For>
              </div>
            </div>
          </Show>
          <div class="flex flex-col gap-1">
            <span class={SECTION}>Package</span>
            <Input
              aria-label="Package URL"
              placeholder="purl (pkg:npm/…)"
              class="h-7 text-[12px]"
              value={props.filters.purl}
              onInput={(e) => props.onChange({ purl: e.currentTarget.value.trim() })}
            />
          </div>
        </PopoverContent>
      </Popover>
      <Popover>
        <PopoverTrigger aria-label="Display options" class={ICON_BUTTON}>
          <SlidersHorizontal size={14} />
        </PopoverTrigger>
        <PopoverContent class="flex w-72 flex-col gap-3 p-3">
          <Choices label="Group by" value={props.groupBy} items={GROUPS} onChange={props.onGroupBy} />
          <Choices label="Sort by" value={props.filters.sort} items={SORTS} onChange={(sort) => props.onChange({ sort })} />
        </PopoverContent>
      </Popover>
      <DropdownMenu>
        <DropdownMenuTrigger aria-label="More actions" class={ICON_BUTTON}>
          <Ellipsis size={14} />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem disabled={props.loading} onSelect={props.onRefresh}>
            Refresh
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
