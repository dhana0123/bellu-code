import { For, Show } from "solid-js";
import { Button } from "@bellucode/ui";
import { hasActiveFilters, type Filters } from "./filters";

export interface Chip {
  key: keyof Filters;
  label: string;
}

const LABELS: Record<keyof Filters, string> = {
  search: "Search",
  severity: "Severity",
  status: "Status",
  type: "Type",
  category: "Category",
  source: "Source",
  asset: "Project",
  purl: "Package",
  ecosystem: "Ecosystem",
  file: "File",
  sort: "Sort",
};

/** One chip per active filter. `assetLabel` replaces the raw asset id with a project name. */
export function activeChips(filters: Filters, assetLabel?: string): Chip[] {
  const chips: Chip[] = [];
  for (const key of Object.keys(LABELS) as (keyof Filters)[]) {
    const value = filters[key];
    if (value === "" || value === "all") continue;
    chips.push({ key, label: `${LABELS[key]}: ${key === "asset" && assetLabel ? assetLabel : value}` });
  }
  return chips;
}

export function FilterChips(props: {
  filters: Filters;
  assetLabel?: string;
  onRemove: (key: keyof Filters) => void;
  onClear: () => void;
}) {
  return (
    <Show when={hasActiveFilters(props.filters)}>
      <div data-slot="filter-chips" role="group" aria-label="Active filters" class="flex flex-wrap items-center gap-2">
        <For each={activeChips(props.filters, props.assetLabel)}>
          {(chip) => (
            <span
              data-chip={chip.key}
              class="inline-flex h-7 items-center gap-1 rounded-md border border-border bg-muted pl-2 pr-1 text-xs text-foreground"
            >
              <span class="truncate">{chip.label}</span>
              <button
                type="button"
                aria-label={`Remove ${chip.label}`}
                class="inline-flex size-5 items-center justify-center rounded-sm text-muted-foreground hover:bg-accent hover:text-accent-foreground"
                onClick={() => props.onRemove(chip.key)}
              >
                ×
              </button>
            </span>
          )}
        </For>
        <Button size="sm" variant="ghost" onClick={props.onClear}>
          Clear filters
        </Button>
      </div>
    </Show>
  );
}
