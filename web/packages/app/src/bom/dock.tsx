import { For, Show } from "solid-js";
import type { BomFinding, BomItem } from "./store";
import { EcosystemMark, parseRelationship, RELATIONSHIP_PROPERTY, RelationshipMark } from "./marks";

/** Findings that name this component: same name, and same version when the finding states one. */
export function findingsFor(item: BomItem, findings: readonly BomFinding[]): BomFinding[] {
  return findings.filter((f) => f.component === item.name && (f.version === "" || f.version === item.version));
}

/** Detail of one selected component on any tab: its facts, vulnerabilities, locations and properties. */
export function BomDock(props: { item: BomItem | undefined; findings: readonly BomFinding[] }) {
  return (
    <Show when={props.item} fallback={<p data-component="bom-dock">Component not found.</p>}>
      {(item) => {
        const relationship = () => parseRelationship(item().properties[RELATIONSHIP_PROPERTY]);
        const vulns = () => findingsFor(item(), props.findings);
        const extra = () => Object.entries(item().properties).filter(([k]) => k !== RELATIONSHIP_PROPERTY);
        return (
          <div data-component="bom-dock">
            <header style={{ display: "flex", gap: "8px", "align-items": "center" }}>
              <EcosystemMark ecosystem={item().ecosystem} />
              <h2 title={item().name} style={{ margin: "0" }}>
                {item().name}
              </h2>
              <Show when={item().version}>
                <span data-cell="version">{item().version}</span>
              </Show>
            </header>
            <dl data-region="facts">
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
              <dd>{item().licenses.length > 0 ? item().licenses.join(", ") : "Unknown"}</dd>
              <Show when={item().purl}>
                <dt>Package URL</dt>
                <dd style={{ "overflow-wrap": "anywhere" }}>{item().purl}</dd>
              </Show>
            </dl>
            <section data-region="vulnerabilities" aria-label="Vulnerabilities">
              <h3>Vulnerabilities ({vulns().length})</h3>
              <Show when={vulns().length > 0} fallback={<p>No known vulnerabilities.</p>}>
                <ul style={{ "list-style": "none", margin: "0", padding: "0" }}>
                  <For each={vulns()}>
                    {(f) => (
                      <li data-severity={f.severity}>
                        <span data-cell="severity">{f.severity}</span> <span>{f.message || f.rule}</span>{" "}
                        <code>{f.rule}</code>
                      </li>
                    )}
                  </For>
                </ul>
              </Show>
            </section>
            <section data-region="locations" aria-label="Locations">
              <h3>Locations ({item().locations.length})</h3>
              <Show when={item().locations.length > 0} fallback={<p>No locations recorded.</p>}>
                <ul style={{ "list-style": "none", margin: "0", padding: "0" }}>
                  <For each={item().locations}>{(l) => <li style={{ "overflow-wrap": "anywhere" }}>{l}</li>}</For>
                </ul>
              </Show>
            </section>
            <Show when={extra().length > 0}>
              <section data-region="properties" aria-label="Properties">
                <h3>Properties</h3>
                <dl>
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
