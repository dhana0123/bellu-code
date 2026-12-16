import { For, Show } from "solid-js";
import { Button, Icon, Input } from "@bellucode/ui";
import { STATUSES, type Filters, type Status } from "./store";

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

const STATUS_LABELS: Record<Status, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
};

export function Toolbar(props: {
  filters: Filters;
  projects: string[];
  ecosystems: { key: string; count: number }[];
  loading: boolean;
  onChange: (patch: Partial<Filters>) => void;
  onClear: () => void;
  onRefresh: () => void;
  clearable: boolean;
}) {
  return (
    <div data-slot="toolbar" role="toolbar" aria-label="Findings filters" style={{ display: "flex", gap: "8px", "flex-wrap": "wrap", "align-items": "center" }}>
      <label>
        <span class="sr-only">Project</span>
        <select
          aria-label="Project"
          data-slot="project-switcher"
          value={props.filters.asset}
          onChange={(e) => props.onChange({ asset: e.currentTarget.value })}
        >
          <option value="">All projects</option>
          <For each={props.projects}>{(p) => <option value={p} selected={p === props.filters.asset}>{p}</option>}</For>
        </select>
      </label>
      <Input
        type="search"
        aria-label="Search findings"
        placeholder="Search findings"
        value={props.filters.search}
        onInput={(e) => props.onChange({ search: e.currentTarget.value })}
      />
      <select
        aria-label="Status"
        value={props.filters.status}
        onChange={(e) => props.onChange({ status: e.currentTarget.value as Filters["status"] })}
      >
        <option value="all">All statuses</option>
        <For each={STATUSES}>{(s) => <option value={s} selected={s === props.filters.status}>{STATUS_LABELS[s]}</option>}</For>
      </select>
      <Input
        aria-label="Package URL"
        placeholder="purl (pkg:npm/…)"
        value={props.filters.purl}
        onInput={(e) => props.onChange({ purl: e.currentTarget.value.trim() })}
      />
      <Show when={props.ecosystems.length > 0}>
        <div role="group" aria-label="Ecosystem" data-slot="ecosystems" style={{ display: "flex", gap: "4px" }}>
          <For each={props.ecosystems}>
            {(eco) => (
              <button
                type="button"
                data-ecosystem={eco.key}
                aria-pressed={props.filters.ecosystem === eco.key}
                onClick={() => props.onChange({ ecosystem: props.filters.ecosystem === eco.key ? "" : eco.key })}
              >
                <Show when={ecosystemLogo(eco.key)}>
                  {(logo) => <Icon name={`ecosystem:${logo()}` as "ecosystem:npm"} size={14} />}
                </Show>{" "}
                {eco.key} ({eco.count})
              </button>
            )}
          </For>
        </div>
      </Show>
      <Show when={props.clearable}>
        <Button size="sm" variant="ghost" onClick={props.onClear}>
          Clear filters
        </Button>
      </Show>
      <Button size="sm" disabled={props.loading} onClick={props.onRefresh}>
        Refresh
      </Button>
    </div>
  );
}
