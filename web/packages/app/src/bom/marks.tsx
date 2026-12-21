import { Badge, Icon, type IconName } from "@bellucode/ui";
import { AppWindow, Brain, Container, Cpu, Database, FileText, HardDrive, Layers, Network, Package, Server, Terminal, Zap } from "lucide-solid";
import { For, Show, type JSX } from "solid-js";

const LOGOS = new Set([
  "alpine", "cocoapods", "dart", "debian", "docker", "elixir", "github", "go", "gradle", "haskell",
  "maven", "npm", "nuget", "packagist", "pypi", "r", "redhat", "rubygems", "rust", "swift",
]);

/** Ecosystem names that are not the logo name (purl `golang` is the Go logo, `cargo` the Rust one). */
const ALIASES: Record<string, string> = { golang: "go", cargo: "rust", gem: "rubygems", composer: "packagist", pip: "pypi", python: "pypi", crates: "rust" };
/** Ecosystem logo name for an ecosystem string, or undefined when the brand assets have none. */
export function ecosystemLogo(ecosystem: string): IconName | undefined {
  const raw = ecosystem.trim().toLowerCase();
  const key = ALIASES[raw] ?? raw;
  return LOGOS.has(key) ? (`ecosystem:${key}` as IconName) : undefined;
}
/** Icon for a component type, used when the ecosystem has no logo (generic packages, AI models, cloud resources). */
const TYPE_ICONS: Record<string, (p: { size: number; class?: string }) => JSX.Element> = {
  library: (p) => <Package {...p} />,
  application: (p) => <AppWindow {...p} />,
  framework: (p) => <Layers {...p} />,
  container: (p) => <Container {...p} />,
  file: (p) => <FileText {...p} />,
  model: (p) => <Brain {...p} />,
  "machine-learning-model": (p) => <Brain {...p} />,
  data: (p) => <Database {...p} />,
  dataset: (p) => <Database {...p} />,
  service: (p) => <Server {...p} />,
  "operating-system": (p) => <Terminal {...p} />,
  device: (p) => <Cpu {...p} />,
  firmware: (p) => <Cpu {...p} />,
  bucket: (p) => <HardDrive {...p} />,
  storage: (p) => <HardDrive {...p} />,
  database: (p) => <Database {...p} />,
  function: (p) => <Zap {...p} />,
  network: (p) => <Network {...p} />,
};
/**
 * The component's mark: the ecosystem logo when there is one, else an icon for its type, else a package.
 * The tile gives every row the same square, so names line up.
 */
export function EcosystemMark(props: { ecosystem: string; type?: string }) {
  const logo = () => ecosystemLogo(props.ecosystem);
  const fallback = () => TYPE_ICONS[(props.type ?? "").trim().toLowerCase()] ?? ((p: { size: number; class?: string }) => <Package {...p} />);
  return (
    <span
      data-component="ecosystem-mark"
      title={props.ecosystem || props.type || undefined}
      class="inline-flex size-6 shrink-0 items-center justify-center rounded-md border border-hairline bg-layer-2 text-muted-foreground"
    >
      <Show when={logo()} fallback={fallback()({ size: 14 })}>
        {(name) => <Icon name={name()} size={14} aria-label={props.ecosystem} />}
      </Show>
    </span>
  );
}
/** Property carrying how a package is depended on, set by the scanner. */
export const RELATIONSHIP_PROPERTY = "bellu-scan:relationship";

export type Relationship = "direct" | "transitive";

/** The relationship when it is one of the two known values. */
export function parseRelationship(value: string | undefined): Relationship | undefined {
  return value === "direct" || value === "transitive" ? value : undefined;
}

/** Direct dependencies point straight at the project; transitive ones branch off another package. */
export function RelationshipMark(props: { relationship: Relationship | undefined }) {
  return (
    <Show when={props.relationship}>
      {(kind) => (
        <svg
          data-component="relationship-mark"
          data-relationship={kind()}
          viewBox="0 0 16 16"
          width="14"
          height="14"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <Show
            when={kind() === "direct"}
            fallback={
              <>
                <circle cx="4" cy="4" r="1.6" />
                <circle cx="12" cy="12" r="1.6" />
                <path d="M4 5.6v2.4a3 3 0 0 0 3 3h3.4" />
              </>
            }
          >
            <path d="M3 8h9" />
            <path d="M9 4.5 12.5 8 9 11.5" />
          </Show>
        </svg>
      )}
    </Show>
  );
}
/** Licence identifiers as badges; a component without any shows a muted "Unknown". */
export function LicenseBadges(props: { licenses: readonly string[] }) {
  return (
    <span data-component="license-badges" class="flex flex-wrap gap-1">
      <Show when={props.licenses.length > 0} fallback={<Badge variant="outline">Unknown</Badge>}>
        <For each={props.licenses}>{(id) => <Badge variant="secondary">{id}</Badge>}</For>
      </Show>
    </span>
  );
}
