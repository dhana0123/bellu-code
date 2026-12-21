import { Show, onMount } from "solid-js";
import { cn } from "@bellucode/ui";
import { ExpandedRow } from "./expanded-row";
import { RowIcon, ScanBar, SeverityChips, StatusLine, scanItem, type ScanItemProps } from "./scan-item";
import { LogView } from "./scan-log";

/**
 * Right dock of the Scanners screen: the scan log of one project with its status and progress bar, every engine
 * with its reason, warnings and tool versions. `embedded` is the shell dock tab, which has its own close button and
 * fills the tab; otherwise it is the drawer of the list/dock layout.
 */
export function ScanDock(props: ScanItemProps & { embedded?: boolean }) {
  const item = scanItem(props);
  const events = () => props.run?.events ?? [];
  // Opening the dock asks for the stored log of a scan that finished before this page loaded.
  onMount(() => props.onOpenLog?.(item.path()));
  return (
    <div data-part="scan-dock" class={cn("flex flex-col gap-4 p-4 text-[13px]", props.embedded && "min-h-full flex-1")}>
      <header class={cn("flex min-w-0 items-start gap-2", !props.embedded && "pr-8")}>
        <RowIcon row={props.row} size={28} />
        <span class="flex min-w-0 flex-col">
          <h2 class="truncate font-semibold text-foreground">{item.name()} logs</h2>
          <span class="break-all font-mono text-[11px] text-muted-foreground">{item.path()}</span>
        </span>
      </header>
      <div class="flex flex-col gap-2">
        <StatusLine item={item} />
        <ScanBar item={item} run={props.run} />
      </div>
      <Show when={item.summary().error}>
        <p data-part="error" class="break-words text-[12px] text-danger">
          {item.summary().error}
        </p>
      </Show>
      <SeverityChips summary={item.summary()} assetId={item.root()?.assetId} />
      <ExpandedRow
        root={item.root()}
        run={props.run}
        planned={props.selected}
        class="flex flex-col gap-3 border-t border-hairline pt-4"
        hideLog
      />
      <Show
        when={events().length > 0}
        fallback={
          <p data-part="no-log" class="text-[12px] text-muted-foreground">
            {props.loadingLog ? "Loading the scan log…" : "Log lines appear here while a scan runs."}
          </p>
        }
      >
        <LogView events={events()} class={props.embedded ? "min-h-64 flex-1" : "h-[40vh]"} />
      </Show>
    </div>
  );
}
