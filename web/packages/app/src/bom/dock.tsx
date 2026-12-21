import { Badge, type BadgeVariant } from "@bellucode/ui";
import { For, Show } from "solid-js";
import type { BomFinding, BomItem } from "./store";
import { EcosystemMark, parseRelationship, LicenseBadges, RELATIONSHIP_PROPERTY, RelationshipMark } from "./marks";

/** Findings that name this component: same name, and same version when the finding states one. */
export function findingsFor(item: BomItem, findings: readonly BomFinding[]): BomFinding[] {
  return findings.filter((f) => f.component === item.name && (f.version === "" || f.version === item.version));
}

function severityVariant(severity: string): BadgeVariant {
  const key = `sev-${severity.toLowerCase()}`;
  return ["sev-critical", "sev-high", "sev-medium", "sev-low", "sev-info"].includes(key) ? (key as BadgeVariant) : "outline";
}
/** Detail of one selected component on any tab: its facts, vulnerabilities, locations and properties. */
export function BomDock(props: { item: BomItem | undefined; findings: readonly BomFinding[] }) {
  return (
    <Show when={props.item} fallback={<p data-component="bom-dock" class="p-4 text-sm text-muted-foreground">Component not found.</p>}>
      {(item) => {
        const relationship = () => parseRelationship(item().properties[RELATIONSHIP_PROPERTY]);
        const vulns = () => findingsFor(item(), props.findings);
        const extra = () => Object.entries(item().properties).filter(([k]) => k !== RELATIONSHIP_PROPERTY);
        return (
          <div data-component="bom-dock" class="flex flex-col gap-4 p-4">
            <header class="flex items-center gap-2">
              <EcosystemMark ecosystem={item().ecosystem} type={item().type} />
              <h2 title={item().name} class="m-0 truncate text-lg font-semibold text-foreground">
                {item().name}
              </h2>
              <Show when={item().version}>
                <Badge variant="outline" data-cell="version">{item().version}</Badge>
              </Show>
            </header>
            <dl data-region="facts" class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm [&_dt]:text-muted-foreground">
              <dt>Type</dt>
              <dd>{item().type || "–"}</dd>
              <dt>Ecosystem</dt>
              <dd>{item().ecosystem || "–"}</dd>
              <dt>Relationship</dt>
              <dd>
                <RelationshipMark relationship={relationship()} />
                {relationship() ?? "–"}
              </dd>
              <dt>Licenses</dt>
              <dd>
                <LicenseBadges licenses={item().licenses} />
              </dd>
              <Show when={item().purl}>
                <dt>Package URL</dt>
                <dd class="break-all">{item().purl}</dd>
              </Show>
            </dl>
            <section data-region="vulnerabilities" aria-label="Vulnerabilities">
              <h3 class="mb-1 text-sm font-semibold text-foreground">Vulnerabilities ({vulns().length})</h3>
              <Show when={vulns().length > 0} fallback={<p>No known vulnerabilities.</p>}>
                <ul class="m-0 list-none p-0">
                  <For each={vulns()}>
                    {(f) => (
                      <li data-severity={f.severity}>
                        <Badge variant={severityVariant(f.severity)} data-cell="severity">{f.severity}</Badge> <span>{f.message || f.rule}</span>{" "}
                        <code>{f.rule}</code>
                      </li>
                    )}
                  </For>
                </ul>
              </Show>
            </section>
            <section data-region="locations" aria-label="Locations">
              <h3 class="mb-1 text-sm font-semibold text-foreground">Locations ({item().locations.length})</h3>
              <Show when={item().locations.length > 0} fallback={<p>No locations recorded.</p>}>
                <ul class="m-0 list-none p-0">
                  <For each={item().locations}>{(l) => <li class="break-all text-sm">{l}</li>}</For>
                </ul>
              </Show>
            </section>
            <Show when={extra().length > 0}>
              <section data-region="properties" aria-label="Properties">
                <h3 class="mb-1 text-sm font-semibold text-foreground">Properties</h3>
                <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm [&_dt]:text-muted-foreground">
                  <For each={extra()}>
                    {([k, v]) => (
                      <>
                        <dt>{k}</dt>
                        <dd>{v}</dd>
                      </>
                    )}
                  </For>
                </dl>
              </section>
            </Show>
          </div>
        );
      }}
    </Show>
  );
}
