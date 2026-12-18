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
    <div data-component="bom-document" data-tab={props.tab} class="flex flex-col gap-3">
      <Show when={props.tabState.data.incomplete.length > 0}>
        <ul data-region="incomplete" aria-label="Incomplete providers" class="m-0 list-none p-0 text-sm text-warning">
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
        <div role="status" aria-label="Loading components" data-region="loading" class="flex flex-col gap-2">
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
        <Table aria-label={`${props.tab} components`}>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Kind</TableHead>
              <TableHead>Version</TableHead>
              <TableHead>License</TableHead>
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
                  class={cn("cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring")}
                  onClick={() => props.onSelect(item.id)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      props.onSelect(item.id);
                    }
                  }}
                >
                  <TableCell>
                    <span class="flex items-center gap-2">
                      <EcosystemMark ecosystem={item.ecosystem} />
                      <span data-cell="name" class="font-medium text-foreground">
                        {item.name}
                      </span>
                    </span>
                  </TableCell>
                  <TableCell data-cell="type">{item.type || "–"}</TableCell>
                  <TableCell data-cell="version">{item.version || "–"}</TableCell>
                  <TableCell>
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
