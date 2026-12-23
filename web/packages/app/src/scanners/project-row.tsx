import { Button, cn } from "@bellucode/ui";
import { ChevronRight, PanelRight, Timer } from "lucide-solid";
import { Show, createSignal, createUniqueId } from "solid-js";
import { formatDuration, totalMs } from "./engine-logic";
import { EngineList } from "./engines";
import { RowIcon, ScanBar, ScanControls, SeverityChips, StatusLine, scanItem, type ScanItemProps } from "./scan-item";

export interface ProjectRowProps extends ScanItemProps {
  /** This row's details are open in the dock. */
  active?: boolean;
  /** Opens the row's scan details in the right dock (the Details button). */
  onOpen: (path: string) => void;
  /** Whether the engine picker is expanded. Without it the row keeps its own state, closed at first. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}

/**
 * One line of the Scanners list: icon, name, status, severity chips, the auto-scan switch and the Scan button.
 * Clicking the line expands the progress bar and engine picker in place. The Details button opens the project's
 * findings, engines and log in the right dock.
 */
export function ProjectRow(props: ProjectRowProps) {
  const [ownOpen, setOwnOpen] = createSignal(false);
  const open = () => props.open ?? ownOpen();
  const setOpen = (next: boolean) => {
    setOwnOpen(next);
    props.onOpenChange?.(next);
  };
  const detailId = createUniqueId();
  const item = scanItem(props);
  /** The engine list needs a scan root; a project that was never scanned gets an empty placeholder. */
  const listRoot = () => item.root() ?? { path: item.path(), status: "never", engines: [] };
  return (
    <li
      data-row={item.path()}
      data-status={item.summary().status}
      data-active={props.active ? "true" : undefined}
      class="border-b border-hairline transition-colors duration-120 last:border-b-0 data-[active=true]:bg-layer-2"
    >
      <div class="flex min-h-14 items-center gap-2 px-3 py-2 text-[13px]">
        <button
          type="button"
          aria-expanded={open()}
          aria-controls={detailId}
          aria-label={`${open() ? "Hide" : "Show"} engines of ${item.name()}`}
          onClick={() => setOpen(!open())}
          class="-my-1 -ml-1.5 flex min-w-0 flex-1 items-center gap-2 rounded-md px-1.5 py-1 text-left transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight size={14} class={cn("shrink-0 text-icon-muted transition-transform duration-120", open() && "rotate-90")} />
          <RowIcon row={props.row} />
          <span class="flex min-w-0 flex-1 flex-col">
            <span class="truncate font-medium text-foreground" title={item.path()}>
              {item.name()}
            </span>
            <StatusLine item={item} />
          </span>
        </button>
        <SeverityChips summary={item.summary()} assetId={item.root()?.assetId} />
        <Button
          variant="ghost"
          size="sm"
          data-part="details"
          data-selected={props.active ? "true" : undefined}
          aria-pressed={props.active === true}
          aria-label={`Details of ${item.name()}`}
          title="Show findings, engines and the log in the side panel"
          onClick={() => props.onOpen(item.path())}
          class="shrink-0 text-muted-foreground hover:text-foreground data-[selected=true]:bg-hover data-[selected=true]:text-foreground"
        >
          <PanelRight size={13} />
          Details
        </Button>
        <ScanControls {...props} item={item} />
      </div>
      <Show when={item.busy() && !open()}>
        <ScanBar item={item} run={props.run} class="mx-3 mb-2 h-1 w-auto" />
      </Show>
      <Show when={item.summary().error}>
        <p data-part="error" class="truncate px-3 pb-2 text-[12px] text-danger" title={item.summary().error}>
          {item.summary().error}
        </p>
      </Show>
      <Show when={props.message}>
        <p role="alert" data-part="message" class="px-3 pb-2 text-[12px] text-danger">
          {props.message}
        </p>
      </Show>
      <Show when={open()}>
        <div id={detailId} data-part="detail" class="flex flex-col gap-3 border-t border-hairline bg-layer-2/40 px-3 py-3">
          <div class="flex items-center gap-3">
            <ScanBar item={item} run={props.run} class="flex-1" />
            <span class="flex shrink-0 items-center gap-2 text-[12px] tabular-nums text-muted-foreground">
              <span>
                {props.selected.length} of {props.engines.length} selected
              </span>
              <span
                data-part="total-estimate"
                title="Estimated time for the selected engines"
                class="inline-flex items-center gap-1 rounded-md border border-hairline bg-layer-2 px-1.5 py-0.5 font-medium text-foreground"
              >
                <Timer size={11} class="text-icon-muted" aria-hidden="true" />
                ~{formatDuration(totalMs(props.selected, item.root()))} total
              </span>
            </span>
          </div>
          <EngineList
            root={listRoot()}
            engines={props.engines}
            selected={props.selected}
            progress={props.run}
            onToggle={(engine, on) => props.onToggleEngine(item.path(), engine, on)}
          />
        </div>
      </Show>
    </li>
  );
}
