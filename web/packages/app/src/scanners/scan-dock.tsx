import { Show } from "solid-js";
import { ExpandedRow } from "./expanded-row";
import { RowIcon, ScanBar, SeverityChips, StatusLine, scanItem, type ScanItemProps } from "./scan-item";

/**
 * Right dock of the Scanners screen: the scan log of one project with its status and progress bar, every engine
 * with its reason, warnings and tool versions.
 */
export function ScanDock(props: ScanItemProps) {
  const item = scanItem(props);
  const hasLog = () => (props.run?.events.length ?? 0) > 0;
  return (
    <div data-part="scan-dock" class="flex flex-col gap-4 p-4 text-[13px]">
      <header class="flex min-w-0 items-start gap-2 pr-8">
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
        logClass="max-h-[60vh]"
      />
      <Show when={!hasLog()}>
        <p data-part="no-log" class="text-[12px] text-muted-foreground">
          Log lines appear here while a scan runs.
        </p>
      </Show>
    </div>
  );
}
