import { Badge, Icon, type IconName } from "@bellucode/ui";
import { For, Show } from "solid-js";

const LOGOS = new Set([
  "alpine", "cocoapods", "dart", "debian", "docker", "elixir", "github", "go", "gradle", "haskell",
  "maven", "npm", "nuget", "packagist", "pypi", "r", "redhat", "rubygems", "rust", "swift",
]);

/** Ecosystem logo name for an ecosystem string, or undefined when the brand assets have none. */
export function ecosystemLogo(ecosystem: string): IconName | undefined {
  const key = ecosystem.trim().toLowerCase();
  return LOGOS.has(key) ? (`ecosystem:${key}` as IconName) : undefined;
}

/** The ecosystem's logo; an ecosystem without one gets its first two letters, and none gets a dash. */
export function EcosystemMark(props: { ecosystem: string }) {
  const logo = () => ecosystemLogo(props.ecosystem);
  return (
    <span data-component="ecosystem-mark" title={props.ecosystem || undefined}>
      <Show when={logo()} fallback={<span aria-hidden="true">{props.ecosystem ? props.ecosystem.slice(0, 2) : "–"}</span>}>
        {(name) => <Icon name={name()} size={16} aria-label={props.ecosystem} />}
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
