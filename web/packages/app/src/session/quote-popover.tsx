import { Quote } from "lucide-solid";
import { createEffect, createSignal, onCleanup, onMount, Show } from "solid-js";

/** Trimmed text of the current selection when it lies inside `el`; empty otherwise. */
export function selectedTextWithin(el: Element | null | undefined): string {
  const sel = typeof window === "undefined" ? null : window.getSelection();
  if (!el || !sel || sel.rangeCount === 0 || sel.isCollapsed) return "";
  const range = sel.getRangeAt(0);
  if (!el.contains(range.startContainer) || !el.contains(range.endContainer)) return "";
  return sel.toString().trim();
}

type Open = { text: string; x: number; y: number };

/**
 * Floating "Quote" button near a text selection inside an assistant message.
 * `root` is the positioned container the popover sits in; coordinates are set
 * as CSS custom properties (no style attribute).
 */
export function QuotePopover(props: { root: () => HTMLElement | undefined; onQuote: (text: string) => void }) {
  const [open, setOpen] = createSignal<Open>();
  let el: HTMLDivElement | undefined;
  const update = () => {
    const root = props.root();
    const sel = window.getSelection();
    if (!root || !sel || sel.rangeCount === 0 || sel.isCollapsed) return setOpen(undefined);
    const range = sel.getRangeAt(0);
    const node = range.commonAncestorContainer;
    const host = (node instanceof Element ? node : node.parentElement)?.closest('article[data-role="assistant"]');
    if (!host || !root.contains(host)) return setOpen(undefined);
    const text = selectedTextWithin(host);
    if (!text) return setOpen(undefined);
    // Older engines (and jsdom) lack Range rects; fall back to the message box.
    const box = typeof range.getBoundingClientRect === "function" ? range.getBoundingClientRect() : host.getBoundingClientRect();
    const base = root.getBoundingClientRect();
    setOpen({ text, x: Math.max(0, box.left - base.left), y: Math.max(0, box.top - base.top - 36) });
  };
  onMount(() => document.addEventListener("selectionchange", update));
  onCleanup(() => document.removeEventListener("selectionchange", update));
  const place = (node: HTMLDivElement) => {
    el = node;
  };
  createEffect(() => {
    const o = open();
    if (!el || !o) return;
    el.style.setProperty("--quote-x", `${o.x}px`);
    el.style.setProperty("--quote-y", `${o.y}px`);
  });
  return (
    <Show when={open()}>
      {(o) => (
        <div
          ref={place}
          data-quote-popover
          class="absolute left-[var(--quote-x)] top-[var(--quote-y)] z-20 rounded-lg border border-hairline bg-layer-2 p-0.5 shadow-md"
        >
          <button
            type="button"
            aria-label="Quote selection"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              const text = o().text.trim();
              if (text) props.onQuote(text);
              window.getSelection()?.removeAllRanges();
              setOpen(undefined);
            }}
            class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[12px] text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Quote size={12} /> Quote
          </button>
        </div>
      )}
    </Show>
  );
}
