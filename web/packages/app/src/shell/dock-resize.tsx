import { createSignal, onCleanup } from "solid-js";

export const DOCK_WIDTH_KEY = "bellu.dock.width";
export const DOCK_MIN = 320;
/** Room the conversation keeps next to the dock. */
export const MAIN_MIN = 360;
const STEP = 24;

/** Clamps a dock width to what fits in a container of `total` pixels. */
export function clampDockWidth(width: number, total: number): number {
  const max = Math.max(DOCK_MIN, total - MAIN_MIN);
  return Math.round(Math.min(Math.max(width, DOCK_MIN), max));
}

function readWidth(): number | null {
  try {
    const v = Number(globalThis.localStorage?.getItem(DOCK_WIDTH_KEY));
    return Number.isFinite(v) && v > 0 ? v : null;
  } catch {
    return null;
  }
}
function writeWidth(width: number | null) {
  try {
    if (width === null) globalThis.localStorage?.removeItem(DOCK_WIDTH_KEY);
    else globalThis.localStorage?.setItem(DOCK_WIDTH_KEY, String(width));
  } catch {
    /* storage unavailable */
  }
}

/**
 * Width of the right dock in pixels, or null for the default half of the main area. The value is
 * published as the `--dock-width` custom property on `host`, which the dock's width class reads.
 */
export function createDockWidth() {
  const [width, setWidthSignal] = createSignal<number | null>(readWidth());
  let host: HTMLElement | undefined;
  const apply = () => {
    const w = width();
    if (!host) return;
    if (w === null) host.style.removeProperty("--dock-width");
    else host.style.setProperty("--dock-width", `${w}px`);
  };
  const setWidth = (w: number | null) => {
    setWidthSignal(w);
    writeWidth(w);
    apply();
  };
  return {
    width,
    setWidth,
    /** The element that carries --dock-width (the main area). */
    bind: (el: HTMLElement) => {
      host = el;
      apply();
    },
    total: () => host?.getBoundingClientRect().width ?? 0,
  };
}
export type DockWidth = ReturnType<typeof createDockWidth>;

/** Drag handle on the dock's start edge. Arrow keys move it by 24 px; double-click restores the default. */
export function DockResizeHandle(props: { width: DockWidth }) {
  const [dragging, setDragging] = createSignal(false);
  let stop: (() => void) | undefined;
  onCleanup(() => stop?.());
  const current = (el: HTMLElement) => props.width.width() ?? (el.nextElementSibling as HTMLElement | null)?.getBoundingClientRect().width ?? DOCK_MIN;
  const onPointerDown = (e: PointerEvent) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const handle = e.currentTarget as HTMLElement;
    const host = handle.parentElement!;
    setDragging(true);
    const move = (ev: PointerEvent) => {
      const rect = host.getBoundingClientRect();
      props.width.setWidth(clampDockWidth(rect.right - ev.clientX, rect.width));
    };
    const up = () => stop?.();
    stop = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      document.body.classList.remove("select-none", "cursor-col-resize");
      setDragging(false);
      stop = undefined;
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    document.body.classList.add("select-none", "cursor-col-resize");
  };
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize tools"
      aria-valuenow={props.width.width() ?? undefined}
      aria-valuemin={DOCK_MIN}
      tabindex="0"
      data-dock-resize
      data-dragging={dragging() ? "" : undefined}
      onPointerDown={onPointerDown}
      onDblClick={() => props.width.setWidth(null)}
      onKeyDown={(e) => {
        if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
        e.preventDefault();
        const el = e.currentTarget as HTMLElement;
        const total = el.parentElement?.getBoundingClientRect().width ?? 0;
        props.width.setWidth(clampDockWidth(current(el) + (e.key === "ArrowLeft" ? STEP : -STEP), total));
      }}
      class="group relative z-10 -me-1 w-1 shrink-0 cursor-col-resize outline-none"
    >
      <span
        aria-hidden="true"
        class="absolute inset-y-0 start-0 w-0.5 bg-transparent transition-colors duration-120 group-hover:bg-primary group-focus-visible:bg-primary group-data-[dragging]:bg-primary"
      />
    </div>
  );
}
