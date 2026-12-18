import { For, Show } from "solid-js";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Input,
} from "@bellucode/ui";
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
  const statusLabel = () => (props.filters.status === "all" ? "All statuses" : STATUS_LABELS[props.filters.status]);
  const projectLabel = () => props.filters.asset || "All projects";
  return (
    <div data-slot="toolbar" role="toolbar" aria-label="Findings filters" class="flex flex-wrap items-center gap-2">
      <Input
        type="search"
        aria-label="Search findings"
        placeholder="Search findings"
        class="w-56"
        value={props.filters.search}
        onInput={(e) => props.onChange({ search: e.currentTarget.value })}
      />
      <DropdownMenu>
        <DropdownMenuTrigger as={Button} size="sm" variant="outline" aria-label={`${projectLabel()}, project`} data-slot="project-switcher">
          {projectLabel()}
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => props.onChange({ asset: "" })}>All projects</DropdownMenuItem>
          <For each={props.projects}>{(p) => <DropdownMenuItem onSelect={() => props.onChange({ asset: p })}>{p}</DropdownMenuItem>}</For>
        </DropdownMenuContent>
      </DropdownMenu>
      <DropdownMenu>
        <DropdownMenuTrigger as={Button} size="sm" variant="outline" aria-label={`${statusLabel()}, status`}>
          {statusLabel()}
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => props.onChange({ status: "all" })}>All statuses</DropdownMenuItem>
          <For each={STATUSES}>{(s) => <DropdownMenuItem onSelect={() => props.onChange({ status: s })}>{STATUS_LABELS[s]}</DropdownMenuItem>}</For>
        </DropdownMenuContent>
      </DropdownMenu>
      <Input
        aria-label="Package URL"
        placeholder="purl (pkg:npm/…)"
        class="w-56"
        value={props.filters.purl}
        onInput={(e) => props.onChange({ purl: e.currentTarget.value.trim() })}
      />
      <Show when={props.ecosystems.length > 0}>
        <div role="group" aria-label="Ecosystem" data-slot="ecosystems" class="flex gap-1">
          <For each={props.ecosystems}>
            {(eco) => (
              <button
                type="button"
                data-ecosystem={eco.key}
                class="inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs aria-pressed:bg-accent aria-pressed:text-accent-foreground"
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
