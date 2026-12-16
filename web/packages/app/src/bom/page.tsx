import { ListDock, Tabs, type TabItem } from "@bellucode/ui";
import { useSearchParams } from "@solidjs/router";
import { createEffect, createMemo, createSignal, on } from "solid-js";
import { ScreenError } from "../shell/errors";
import { BomDock } from "./dock";
import { ComponentList } from "./document";
import { BOM_TABS, createBomStore, filterItems, parseTab, TAB_LABELS, type BomStore } from "./store";

const TAB_ITEMS: readonly TabItem[] = BOM_TABS.map((id) => ({ id, label: TAB_LABELS[id] }));

/** BOM screen: SBOM, AI-BOM and Cloud-BOM tabs, each a component list with a right dock. */
export function BomPage(props: { store?: BomStore }) {
  const store = props.store ?? createBomStore();
  const [params, setParams] = useSearchParams();
  const tab = () => parseTab(params.tab);
  const [search, setSearch] = createSignal("");

  // Load a tab the first time it is shown.
  createEffect(
    on(tab, (t) => {
      if (store.state[t].status === "idle") void store.load(t);
    }),
  );

  const tabState = () => store.state[tab()];
  const items = createMemo(() => filterItems(tabState().data.items, search()));
  // Switching tabs drops the selection, since ids belong to one document.
  const switchTab = (id: string) => setParams({ tab: id, item: undefined });

  return (
    <section data-screen="BOM" aria-label="BOM">
      <h1>BOM</h1>
      <Tabs tabs={TAB_ITEMS} value={tab()} onChange={switchTab} aria-label="BOM documents">
        <ScreenError error={tabState().error} onRetry={() => void store.load(tab())}>
          <input
            type="search"
            aria-label="Search components"
            placeholder="Search components"
            value={search()}
            onInput={(e) => setSearch(e.currentTarget.value)}
          />
          <ListDock
            aria-label="Component details"
            list={(ctx) => (
              <ComponentList tab={tab()} tabState={tabState()} items={items()} selected={ctx.selected} onSelect={ctx.select} />
            )}
            dock={(id) => <BomDock item={tabState().data.items.find((i) => i.id === id)} findings={tabState().data.findings} />}
          />
        </ScreenError>
      </Tabs>
    </section>
  );
}
