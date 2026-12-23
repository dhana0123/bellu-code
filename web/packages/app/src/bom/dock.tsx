import { Badge, Button, type BadgeVariant } from "@bellucode/ui";
import { Sparkles } from "lucide-solid";
import { For, Show, type JSX } from "solid-js";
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

// Same type scale as the finding card: 13px text, 12px muted labels, hairline between sections.
const SECTION = "flex flex-col gap-2 border-t border-hairline px-4 py-3";
const LABEL = "m-0 text-[12px] font-medium text-muted-foreground";
const MUTED = "m-0 text-[13px] leading-5 text-muted-foreground";
const FOLD = "cursor-pointer select-none text-[12px] font-medium text-muted-foreground hover:text-foreground";
/** Locations listed up front; longer lists start folded. */
const OPEN_LOCATIONS = 3;

function Row(props: { label: string; children: JSX.Element }) {
  return (
    <div class="grid grid-cols-[84px_minmax(0,1fr)] items-baseline gap-3 text-[13px] leading-5">
      <dt class="min-w-0 break-words text-[12px] text-muted-foreground">{props.label}</dt>
      <dd class="m-0 min-w-0 text-foreground">{props.children}</dd>
    </div>
  );
}

/**
 * Detail of one selected component on any tab: what it is, its vulnerabilities, where it is used and its properties.
 * Rows without a value are left out. `onAsk` opens a chat about the component.
 */
export function BomDock(props: { item: BomItem | undefined; findings: readonly BomFinding[]; onAsk?: (item: BomItem, vulns: BomFinding[]) => void }) {
  return (
    <Show when={props.item} fallback={<p data-component="bom-dock" class="p-4 text-[13px] text-muted-foreground">Component not found.</p>}>
      {(item) => {
        const relationship = () => parseRelationship(item().properties[RELATIONSHIP_PROPERTY]);
        const vulns = () => findingsFor(item(), props.findings);
        const extra = () => Object.entries(item().properties).filter(([k]) => k !== RELATIONSHIP_PROPERTY);
        return (
          <div data-component="bom-dock" class="flex flex-col text-[13px]">
            <header class="flex items-center gap-2 px-4 py-3">
              <EcosystemMark ecosystem={item().ecosystem} type={item().type} />
              <h2 title={item().name} class="m-0 min-w-0 truncate text-[13px] leading-5 font-medium text-foreground">
                {item().name}
              </h2>
              <Show when={item().version}>
                <Badge variant="outline" data-cell="version">{item().version}</Badge>
              </Show>
              <span class="flex-1" />
              <Show when={props.onAsk}>
                {(ask) => (
                  <Button
                    variant="outline"
                    size="sm"
                    data-action="ask"
                    aria-label={`Ask Bellu Code about ${item().name}`}
                    onClick={() => ask()(item(), vulns())}
                  >
                    <Sparkles size={13} />
                    Ask
                  </Button>
                )}
              </Show>
            </header>
            <dl data-region="facts" class="m-0 flex flex-col gap-1.5 border-t border-hairline px-4 py-3">
              <Show when={item().type}>
                <Row label="Type">{item().type}</Row>
              </Show>
              <Show when={item().ecosystem}>
                <Row label="Ecosystem">{item().ecosystem}</Row>
              </Show>
              <Show when={relationship()}>
                {(rel) => (
                  <Row label="Relationship">
                    <span class="inline-flex items-center gap-1.5">
                      <RelationshipMark relationship={rel()} />
                      {rel()}
                    </span>
                  </Row>
                )}
              </Show>
              <Row label="License">
                <LicenseBadges licenses={item().licenses} />
              </Row>
              <Show when={item().purl}>
                <Row label="Package URL">
                  <span class="break-all font-mono text-[12px] text-muted-foreground">{item().purl}</span>
                </Row>
              </Show>
            </dl>
            <section data-region="vulnerabilities" aria-label="Vulnerabilities" class={SECTION}>
              <h3 class={LABEL}>Vulnerabilities{vulns().length > 0 ? ` (${vulns().length})` : ""}</h3>
              <Show when={vulns().length > 0} fallback={<p class={MUTED}>No known vulnerabilities.</p>}>
                <ul class="m-0 flex list-none flex-col gap-2 p-0">
                  <For each={vulns()}>
                    {(f) => (
                      <li data-severity={f.severity} class="flex items-start gap-2 leading-5">
                        <Badge variant={severityVariant(f.severity)} data-cell="severity" class="mt-px shrink-0">{f.severity}</Badge>
                        <span class="min-w-0">
                          <span class="block text-foreground">{f.message || f.rule}</span>
                          <code class="font-mono text-[12px] text-muted-foreground">{f.rule}</code>
                        </span>
                      </li>
                    )}
                  </For>
                </ul>
              </Show>
            </section>
            <Show when={item().locations.length > 0}>
              <section data-region="locations" aria-label="Locations" class={SECTION}>
                <details open={item().locations.length <= OPEN_LOCATIONS} class="flex flex-col gap-1.5">
                  <summary class={FOLD}>Found in ({item().locations.length})</summary>
                  <ul class="m-0 mt-1.5 flex list-none flex-col gap-1 p-0">
                    <For each={item().locations}>{(l) => <li class="break-all font-mono text-[12px] leading-5 text-muted-foreground">{l}</li>}</For>
                  </ul>
                </details>
              </section>
            </Show>
            <Show when={extra().length > 0}>
              <section data-region="properties" aria-label="Properties" class={SECTION}>
                <details class="flex flex-col gap-1.5">
                  <summary class={FOLD}>Properties ({extra().length})</summary>
                  <dl class="m-0 mt-1.5 flex flex-col gap-1.5">
                    <For each={extra()}>{([k, v]) => <Row label={k}>{v}</Row>}</For>
                  </dl>
                </details>
              </section>
            </Show>
          </div>
        );
      }}
    </Show>
  );
}
