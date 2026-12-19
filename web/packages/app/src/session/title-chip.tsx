import { cn, Popover, PopoverContent, PopoverTrigger, type TileHue } from "@bellucode/ui";
import { Show } from "solid-js";
import { ProjectIcon } from "../projects/project-icon";
import { useNavigate } from "@solidjs/router";
import { Folder, Laptop, Plus } from "lucide-solid";
import { createSignal, onCleanup } from "solid-js";
import { focusHomeSearch } from "../shell/nav-sidebar";

const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

/** Session title in the top bar; hovering or clicking shows where the session runs. View only. */
export function SessionTitleChip(props: { title: string; location: string; host?: string; project?: { name: string; hue: TileHue } }) {
  const navigate = useNavigate();
  const [open, setOpen] = createSignal(false);
  let closeTimer: ReturnType<typeof setTimeout> | undefined;
  const show = () => {
    clearTimeout(closeTimer);
    setOpen(true);
  };
  const hide = () => {
    clearTimeout(closeTimer);
    closeTimer = setTimeout(() => setOpen(false), 120);
  };
  onCleanup(() => clearTimeout(closeTimer));

  return (
    <div class="flex min-w-0 items-center gap-1">
      <Show when={props.project}>
        {(p) => (
          <span data-breadcrumb-project class="flex min-w-0 shrink items-center gap-1.5 text-[13px] leading-4 text-muted-foreground">
            <ProjectIcon name={p().name} hue={p().hue} />
            <span class="min-w-0 max-w-40 truncate">{p().name}</span>
            <span aria-hidden="true" class="text-fg-faint">
              /
            </span>
          </span>
        )}
      </Show>
      <Popover open={open()} onOpenChange={setOpen} placement="bottom-start" gutter={6}>
        <PopoverTrigger
          data-session-title
          onPointerEnter={show}
          onPointerLeave={hide}
          class={cn(
            "flex h-7 max-w-[360px] min-w-0 items-center gap-1.5 rounded-md border border-hairline bg-layer-1 px-2",
            "text-[13px] leading-4 text-foreground transition-colors duration-120 hover:bg-layer-2",
            "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[expanded]:bg-layer-2",
          )}
        >
          <span class="min-w-0 truncate">{props.title}</span>
          <Laptop size={13} class="shrink-0 text-icon-muted" aria-hidden="true" />
        </PopoverTrigger>
        <PopoverContent
          onPointerEnter={show}
          onPointerLeave={hide}
          class="flex w-[240px] flex-col gap-1.5 border border-hairline p-3"
        >
          <p class="truncate text-[13px] leading-4 font-medium text-foreground">{props.title}</p>
          <p class="flex min-w-0 items-center gap-1.5 text-[12px] leading-4 text-muted-foreground">
            <Folder size={13} class="shrink-0 text-icon-muted" aria-hidden="true" />
            <span class="min-w-0 truncate">{props.location}</span>
          </p>
          <p class="ps-[19px] text-[12px] leading-4 text-fg-faint">{props.host ?? "Local"}</p>
        </PopoverContent>
      </Popover>
      <button type="button" aria-label="New session" title="New session" class={ICON_BUTTON} onClick={() => focusHomeSearch(navigate, "")}>
        <Plus size={15} />
      </button>
    </div>
  );
}
