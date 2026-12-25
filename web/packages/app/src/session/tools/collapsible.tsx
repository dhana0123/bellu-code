import { cn, IsoLoader } from "@bellucode/ui";
import { AlertCircle, CheckCircle2, ChevronRight, CircleDashed } from "lucide-solid";
import { createEffect, createSignal, useContext, type JSX, Match, onCleanup, Show, Switch } from "solid-js";
import { BodyQueueContext } from "./body-queue";
import { useFollowAnchor } from "../follow-context";
import { useExpansion } from "../logic/expansion";
const FALLBACK_HEIGHT = 120;
/** Last measured body height per memory key, used to size the placeholder when a row remounts. */
const measured = new Map<string, number>();
/**
 * Queue order: a module-level counter taken at request time. Rows mount top to bottom, so a later request
 * is a lower row and gets a higher order, which the queue runs first (bottom-most body first).
 */
let requestCounter = 0;

/**
 * Disclosure card: the body height animates through a grid-rows transition, the chevron rotates.
 * `open` is the initial state, read once on mount. With a `memoryKey` the user's choice is kept in the session
 * view's expansion memory and wins over `open` when the card remounts (Req 10.14).
 */
export function Collapsible(props: {
  open?: boolean;
  memoryKey?: string;
  header: JSX.Element;
  aside?: JSX.Element;
  children: JSX.Element;
  part: string;
  status?: string;
}) {
  const memory = useExpansion();
  const anchor = useFollowAnchor();
  const remembered = props.memoryKey !== undefined ? memory?.get(props.memoryKey) : undefined;
  const [open, setOpenSignal] = createSignal(remembered ?? props.open ?? false);
  const setOpen = (value: boolean) => {
    setOpenSignal(value);
    if (props.memoryKey !== undefined) memory?.set(props.memoryKey, value);
  };
  const queue = useContext(BodyQueueContext);
  // Without a queue, or when closed, the body mounts at once. Only a default-open body waits for a frame.
  const [mounted, setMounted] = createSignal(!queue || !open());
  let cancel: (() => void) | undefined;
  let bodyEl: HTMLDivElement | undefined;
  // Read once: during disposal the prop getter may reach an already-unmounted parent accessor.
  const heightKey = props.memoryKey;
  if (!mounted() && queue) cancel = queue.request(++requestCounter, () => { cancel = undefined; setMounted(true); });
  const mountNow = () => {
    cancel?.();
    cancel = undefined;
    setMounted(true);
  };
  onCleanup(() => {
    cancel?.();
    cancel = undefined;
    if (heightKey !== undefined && bodyEl && bodyEl.offsetHeight > 0) measured.set(heightKey, bodyEl.offsetHeight);
  });
  const placeholderHeight = () => (heightKey !== undefined ? measured.get(heightKey) : undefined) ?? FALLBACK_HEIGHT;
  return (
    <div data-part={props.part} data-status={props.status} data-state={open() ? "open" : "closed"} class="rounded-lg border border-hairline bg-layer-1 text-foreground">
      <div class="flex items-center">
        <button
          type="button"
          aria-expanded={open()}
          onClick={(e) => {
            const toggle = () => {
              if (!open()) mountNow();
              setOpen(!open());
            };
            if (anchor) anchor(e.currentTarget as HTMLElement, toggle);
            else toggle();
          }}
          class="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronRight class={cn("size-4 shrink-0 transition-transform duration-150", open() && "rotate-90")} />
          {props.header}
        </button>
        {props.aside}
      </div>
      <div class={cn("grid transition-[grid-template-rows] duration-150", open() ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <div class="min-h-0 overflow-hidden" aria-hidden={!open()}>
          <Show
            when={mounted()}
            fallback={<div data-body-placeholder ref={(el) => createEffect(() => { el.style.height = `${placeholderHeight()}px`; })} />}
          >
            <div ref={bodyEl} class="space-y-2 border-t border-hairline p-3">{props.children}</div>
          </Show>
        </div>
      </div>
    </div>
  );
}

export function StatusIcon(props: { status: string }) {
  return (
    <Switch fallback={<CircleDashed class="size-4 text-muted-foreground" data-icon="pending" />}>
      <Match when={props.status === "completed"}>
        <CheckCircle2 class="size-4 text-success" data-icon="completed" />
      </Match>
      <Match when={props.status === "error"}>
        <AlertCircle class="size-4 text-danger" data-icon="error" />
      </Match>
      <Match when={props.status === "running"}>
        <IsoLoader size={16} class="text-muted-foreground" data-icon="running" />
      </Match>
    </Switch>
  );
}
