import { Skeleton, Table, TableBody, TableCell, TableHead, TableHeader, TableRow, cn } from "@bellucode/ui";
import { For, Show } from "solid-js";
import { EcosystemMark, LicenseBadges } from "./marks";
import type { BomItem, BomTab, TabState } from "./store";
const EMPTY: Record<BomTab, string> = {
  sbom: "No SBOM yet. Run a scan to produce one.",
  aibom: "No AI components found.",
  cloudbom: "No cloud components found.",
};
const SKELETON_ROWS = [0, 1, 2, 3, 4];
/** Component table of one BOM document. Rows are focusable so selection works from the keyboard. */
export function ComponentList(props: {
  tab: BomTab;
  tabState: TabState;
  items: readonly BomItem[];
  selected: string | undefined;
  onSelect: (id: string) => void;
}) {
  const loading = () => props.tabState.status === "loading" && props.tabState.data.items.length === 0;
  return (
    // The table container's overflow-x would trap the sticky header; the list region scrolls both ways instead.
    <div data-component="bom-document" data-tab={props.tab} class="flex flex-col [&_[data-slot=table-container]]:overflow-visible">
      <Show when={props.tabState.data.incomplete.length > 0}>
        <ul data-region="incomplete" aria-label="Incomplete providers" class="m-0 list-none border-b border-hairline px-4 py-2 text-[12px] text-warning-foreground">
          <For each={props.tabState.data.incomplete}>
            {(gap) => (
              <li>
                {gap.provider}: {gap.cause}
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show when={loading()}>
        <div role="status" aria-label="Loading components" data-region="loading" class="flex flex-col gap-2 p-4">
          <For each={SKELETON_ROWS}>{() => <Skeleton class="h-8 w-full" />}</For>
        </div>
      </Show>
      <Show
        when={props.items.length > 0}
        fallback={
          <Show when={props.tabState.status === "ready"}>
            <p data-region="empty" class="py-8 text-center text-sm text-muted-foreground">
              {props.tabState.data.items.length > 0 ? "No components match." : EMPTY[props.tab]}
            </p>
          </Show>
        }
      >
        <Table aria-label={`${props.tab} components`} class="text-[13px]">
          <TableHeader class="sticky top-0 z-[1] bg-layer-2 [&_tr]:border-hairline">
            <TableRow class="border-hairline hover:bg-transparent">
              <TableHead class="h-9 px-3 text-[12px] font-medium text-muted-foreground">Name</TableHead>
              <TableHead class="h-9 px-3 text-[12px] font-medium text-muted-foreground">Kind</TableHead>
              <TableHead class="h-9 px-3 text-[12px] font-medium text-muted-foreground">Version</TableHead>
              <TableHead class="h-9 px-3 text-[12px] font-medium text-muted-foreground">License</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <For each={props.items}>
              {(item) => (
                <TableRow
                  data-component-id={item.id}
                  data-state={props.selected === item.id ? "selected" : undefined}
                  aria-selected={props.selected === item.id}
                  tabIndex={0}
                  class={cn(
                    "h-10 cursor-pointer border-hairline hover:bg-hover/60 focus-visible:bg-hover focus-visible:outline-none",
                    props.selected === item.id && "bg-selected",
                  )}
                  onClick={() => props.onSelect(item.id)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      props.onSelect(item.id);
                    }
                  }}
                >
                  <TableCell class="px-3 py-0">
                    <span class="flex items-center gap-2">
                      <EcosystemMark ecosystem={item.ecosystem} type={item.type} />
                      <span data-cell="name" class="font-medium text-foreground">
                        {item.name}
                      </span>
                    </span>
                  </TableCell>
                  <TableCell data-cell="type" class="px-3 py-0 text-muted-foreground">{item.type || "–"}</TableCell>
                  <TableCell data-cell="version" class="px-3 py-0 font-mono text-[12px] text-muted-foreground">{item.version || "–"}</TableCell>
                  <TableCell class="px-3 py-0">
                    <LicenseBadges licenses={item.licenses} />
                  </TableCell>
                </TableRow>
              )}
            </For>
          </TableBody>
        </Table>
      </Show>
    </div>
  );
}
export { ecosystemLogo, EcosystemMark } from "./marks";
