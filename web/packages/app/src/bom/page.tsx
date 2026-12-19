import { Input, ListDock, TabsList, TabsRoot, TabsTrigger } from "@bellucode/ui";
import { useSearchParams } from "@solidjs/router";
import { createEffect, createMemo, createSignal, For, on } from "solid-js";
import { ScreenError } from "../shell/errors";
import { BomDock } from "./dock";
import { ComponentList } from "./document";
import { BOM_TABS, createBomStore, filterItems, parseTab, TAB_LABELS, type BomStore } from "./store";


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
    <section data-screen="BOM" aria-label="BOM" class="flex h-full min-h-0 flex-col gap-4 p-6">
      <h1 class="text-[15px] font-semibold text-foreground">BOM</h1>
      <TabsRoot value={tab()} onChange={switchTab} aria-label="BOM documents" class="min-h-0 flex-1">
        <TabsList aria-label="BOM documents" class="self-start">
          <For each={BOM_TABS}>{(id) => <TabsTrigger value={id}>{TAB_LABELS[id]}</TabsTrigger>}</For>
        </TabsList>
        <ScreenError error={tabState().error} onRetry={() => void store.load(tab())}>
          <div class="flex items-center gap-4">
            <Input
              type="search"
              aria-label="Search components"
              placeholder="Search components"
              class="max-w-sm"
              value={search()}
              onInput={(e) => setSearch(e.currentTarget.value)}
            />
            <p role="status" data-region="count" class="text-sm text-muted-foreground">
              {items().length === tabState().data.items.length
                ? `${items().length} components`
                : `${items().length} of ${tabState().data.items.length} components`}
            </p>
          </div>
          <ListDock
            aria-label="Component details"
            list={(ctx) => (
              <ComponentList tab={tab()} tabState={tabState()} items={items()} selected={ctx.selected} onSelect={ctx.select} />
            )}
            dock={(id) => <BomDock item={tabState().data.items.find((i) => i.id === id)} findings={tabState().data.findings} />}
          />
        </ScreenError>
      </TabsRoot>
    </section>
  );
}
