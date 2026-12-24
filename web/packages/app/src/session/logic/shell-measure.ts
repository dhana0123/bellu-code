// DOM measurement for the shell card: turns the card's content width into a column count.
// shell-display.ts stays pure; this file holds the browser-only parts.
import { createSignal, onCleanup, onMount } from "solid-js";
import { SHELL_COLUMNS } from "./shell-display";

const SAMPLE = 100;
const widths = new Map<string, number>();

const positive = (n: number) => typeof n === "number" && Number.isFinite(n) && n > 0;

/** floor(contentWidth / charWidth); SHELL_COLUMNS when either is not a positive finite number. */
export function columnsFor(contentWidth: number, charWidth: number): number {
  if (!positive(contentWidth) || !positive(charWidth)) return SHELL_COLUMNS;
  return Math.floor(contentWidth / charWidth);
}

/**
 * Width of one monospace character in el's font. Measured with a hidden span of 100 "0"
 * characters and cached per computed font string. Returns 0 when it cannot be measured.
 */
export function monoCharWidth(el: Element): number {
  const doc = el.ownerDocument;
  const view = doc?.defaultView;
  if (!doc || !view) return 0;
  const style = view.getComputedStyle(el);
  const font =
    style.font ||
    `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  const hit = widths.get(font);
  if (hit !== undefined) return hit;
  const span = doc.createElement("span");
  span.textContent = "0".repeat(SAMPLE);
  span.style.cssText =
    "position:absolute;visibility:hidden;white-space:pre;pointer-events:none;left:-9999px;top:0;font:inherit;letter-spacing:normal";
  el.appendChild(span);
  const width = span.getBoundingClientRect().width / SAMPLE;
  span.remove();
  if (!positive(width)) return 0;
  widths.set(font, width);
  return width;
}

/** Solid accessor for the card's column count. Starts at SHELL_COLUMNS and follows resizes. */
export function createShellColumns(el: () => HTMLElement | undefined): () => number {
  const [columns, setColumns] = createSignal(SHELL_COLUMNS);
  onMount(() => {
    const target = el();
    if (!target || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver((entries) => {
      const entry = entries[entries.length - 1];
      const width = entry ? entry.contentRect.width : target.clientWidth;
      setColumns(columnsFor(width, monoCharWidth(target)));
    });
    observer.observe(target);
    onCleanup(() => observer.disconnect());
  });
  return columns;
}
