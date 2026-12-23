import { Button, Input, ListDock, TabsList, TabsRoot, TabsTrigger, useSelectedItem } from "@bellucode/ui";
import { useNavigate, useSearchParams } from "@solidjs/router";
import { Search, Sparkles } from "lucide-solid";
import { createEffect, createMemo, createSignal, For, on, Show } from "solid-js";
import { ScreenError } from "../shell/errors";
import { useDock } from "../shell/right-dock";
import { chatWithPrompt } from "../customize/setup-prompts";
import { componentPrompt, documentPrompt } from "./ask";
import { BomDock } from "./dock";
import { ComponentList } from "./document";
import { BOM_TABS, createBomStore, filterItems, parseTab, TAB_LABELS, type BomFinding, type BomItem, type BomStore } from "./store";
/** Dock tab key of the selected component. */
const COMPONENT_PANEL = "bom-component";
/**
 * BOM screen: SBOM, AI-BOM and Cloud-BOM tabs, each a component list. Inside the shell the details open in its
 * right dock, the same dock sessions and findings use; the selected id stays in the `item` query.
 */
export function BomPage(props: { store?: BomStore }) {
  const store = props.store ?? createBomStore();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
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
  // Ask opens a new chat with the question ready to send; the user can edit it first.
  const askAboutComponent = (item: BomItem, vulns: BomFinding[]) => navigate(chatWithPrompt(componentPrompt(tab(), item, vulns)));
  const askAboutDocument = () => navigate(chatWithPrompt(documentPrompt(tab(), tabState().data.items.length, tabState().data.findings.length)));
  const dock = useDock();
  const selection = useSelectedItem();
  const selectedItem = () => tabState().data.items.find((i) => i.id === selection.selected());
  const showsComponent = () => dock?.open() === true && dock.panels().some((p) => p.key === COMPONENT_PANEL);
  if (dock) {
    createEffect(
      on(selection.selected, (id) => {
        if (!id) {
          dock.closePanel(COMPONENT_PANEL);
          return;
        }
        if (showsComponent()) {
          dock.selectPanel(COMPONENT_PANEL);
          return;
        }
        dock.openPanel({
          key: COMPONENT_PANEL,
          title: () => selectedItem()?.name ?? "Component",
          render: () => (
            <Show when={selection.selected()} keyed>
              {(current) => <BomDock item={tabState().data.items.find((i) => i.id === current)} findings={tabState().data.findings} onAsk={askAboutComponent} />}
            </Show>
          ),
        });
      }),
    );
    // Closing the dock tab clears the selection.
    createEffect(
      on(
        showsComponent,
        (shown) => {
          if (!shown && selection.selected()) selection.close();
        },
        { defer: true },
      ),
    );
  }
  const list = (selected: string | undefined, onSelect: (id: string) => void) => (
    <ComponentList tab={tab()} tabState={tabState()} items={items()} selected={selected} onSelect={onSelect} />
  );
  return (
    <section data-screen="BOM" aria-label="BOM" class="flex h-full min-h-0 flex-col text-[13px]">
      {/* The top bar shows no page title; the heading is for screen readers. */}
      <h1 class="sr-only">BOM</h1>
      <TabsRoot value={tab()} onChange={switchTab} aria-label="BOM documents" class="min-h-0 flex-1 gap-0">
        <div data-slot="toolbar" role="toolbar" aria-label="BOM filters" class="flex h-11 shrink-0 items-center gap-2 border-b border-hairline px-3">
          <TabsList aria-label="BOM documents" class="h-7 gap-0.5 bg-layer-2 p-0.5">
            <For each={BOM_TABS}>{(id) => <TabsTrigger value={id} class="h-6 px-2.5 text-[12px]">{TAB_LABELS[id]}</TabsTrigger>}</For>
          </TabsList>
          <p role="status" data-region="count" class="m-0 text-[12px] tabular-nums text-muted-foreground">
            {items().length === tabState().data.items.length
              ? `${items().length} components`
              : `${items().length} of ${tabState().data.items.length} components`}
          </p>
          <span class="flex-1" />
          <Show when={tabState().data.items.length > 0}>
            <Button variant="outline" size="sm" data-action="ask-bom" aria-label={`Ask Bellu Code about the ${TAB_LABELS[tab()]}`} onClick={askAboutDocument}>
              <Sparkles size={13} />
              Ask
            </Button>
          </Show>
          <label class="flex h-7 w-48 items-center gap-1.5 rounded-md border border-hairline bg-layer-1 px-2 focus-within:ring-2 focus-within:ring-ring">
            <Search size={13} class="shrink-0 text-icon-muted" />
            <Input
              type="search"
              aria-label="Search components"
              placeholder="Search"
              class="h-6 border-0 bg-transparent px-0 text-[12px] shadow-none focus-visible:ring-0"
              value={search()}
              onInput={(e) => setSearch(e.currentTarget.value)}
            />
          </label>
        </div>
        {/*
          Only the list scrolls; the toolbar above stays in place. ScreenError wraps the list in a plain div,
          so that div is stretched here, which gives the list's h-full a real height to fill.
        */}
        <div class="flex min-h-0 flex-1 flex-col [&>[data-component=request-error]]:flex [&>[data-component=request-error]]:min-h-0 [&>[data-component=request-error]]:flex-1 [&>[data-component=request-error]]:flex-col">
          <ScreenError error={tabState().error} onRetry={() => void store.load(tab())}>
            <Show
              when={!dock}
              fallback={<div class="min-h-0 flex-1 overflow-auto">{list(showsComponent() ? selection.selected() : undefined, (id) => selection.select(id))}</div>}
            >
              <ListDock
                aria-label="Component details"
                list={(ctx) => list(ctx.selected, ctx.select)}
                dock={(id) => <BomDock item={tabState().data.items.find((i) => i.id === id)} findings={tabState().data.findings} onAsk={askAboutComponent} />}
              />
            </Show>
          </ScreenError>
        </div>
      </TabsRoot>
    </section>
  );
}
