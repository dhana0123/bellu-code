import { For, Show } from "solid-js";
import { EcosystemMark } from "./marks";
import type { BomItem, BomTab, TabState } from "./store";

const EMPTY: Record<BomTab, string> = {
  sbom: "No SBOM yet. Run a scan to produce one.",
  aibom: "No AI components found.",
  cloudbom: "No cloud components found.",
};

/** Component list of one BOM document. Rows are buttons so selection works from the keyboard. */
export function ComponentList(props: {
  tab: BomTab;
  tabState: TabState;
  items: readonly BomItem[];
  selected: string | undefined;
  onSelect: (id: string) => void;
}) {
  return (
    <div data-component="bom-document" data-tab={props.tab}>
      <Show when={props.tabState.status === "loading" && props.tabState.data.items.length === 0}>
        <p role="status">Loading…</p>
      </Show>
      <Show when={props.tabState.data.incomplete.length > 0}>
        <ul data-region="incomplete" aria-label="Incomplete providers">
          <For each={props.tabState.data.incomplete}>
            {(gap) => (
              <li>
                {gap.provider}: {gap.cause}
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show
        when={props.items.length > 0}
        fallback={
          <Show when={props.tabState.status === "ready"}>
            <p data-region="empty">{props.tabState.data.items.length > 0 ? "No components match." : EMPTY[props.tab]}</p>
          </Show>
        }
      >
        <ul role="list" aria-label={`${props.tab} components`} style={{ "list-style": "none", margin: "0", padding: "0" }}>
          <For each={props.items}>
            {(item) => (
              <li>
                <button
                  type="button"
                  data-component-id={item.id}
                  aria-current={props.selected === item.id ? "true" : undefined}
                  onClick={() => props.onSelect(item.id)}
                  style={{ display: "flex", gap: "8px", width: "100%", "text-align": "left", "align-items": "center" }}
                >
                  <EcosystemMark ecosystem={item.ecosystem} />
                  <span data-cell="name">{item.name}</span>
                  <span data-cell="version">{item.version || "–"}</span>
                  <span data-cell="type">{item.type}</span>
                </button>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </div>
  );
}

export { ecosystemLogo, EcosystemMark } from "./marks";
