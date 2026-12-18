import type { Message, Part } from "@bellucode/client";
import { Button, Input } from "@bellucode/ui";
import { ChevronDown, ChevronUp, X } from "lucide-solid";
import { createEffect, createMemo, createSignal, on, onCleanup, onMount, Show } from "solid-js";
import { debounce } from "./logic/debounce";
import { findMatches } from "./logic/search";
import { highlightMatches } from "./search-highlight";
export const SEARCH_DEBOUNCE_MS = 150;
/** The "k of N" / "No results" text; also the polite live-region announcement. */
export function matchLabel(query: string, count: number, current: number): string {
  if (query === "") return "";
  return count === 0 ? "No results" : `${current + 1} of ${count}`;
}
/**
 * In-conversation search bar. Opens on Ctrl/Cmd+F while focus is inside `root`, closes on Escape
 * (restoring the previous focus). Navigating reveals the match's turn (growing the render window)
 * and scrolls its message into view.
 */
export function SessionSearch(props: {
  /** The session screen element; the shortcut only applies while focus is inside it. */
  root: () => HTMLElement | undefined;
  messages: readonly Message[];
  parts: Record<string, Part[]>;
  /** Mounts the turn of a message and reports whether it is mounted. */
  reveal: (messageId: string) => boolean;
  /** Reports open state so the screen can stop the timeline following the end. */
  onOpenChange?: (open: boolean) => void;
}) {
  const [open, setOpen] = createSignal(false);
  const [text, setText] = createSignal("");
  const [query, setQuery] = createSignal("");
  const [current, setCurrent] = createSignal(0);
  let input: HTMLInputElement | undefined;
  let previous: HTMLElement | null = null;
  const apply = debounce((q: string) => setQuery(q), SEARCH_DEBOUNCE_MS);
  const matches = createMemo(() => (open() ? findMatches([...props.messages], props.parts, query()) : []));
  const index = () => Math.min(current(), Math.max(0, matches().length - 1));
  const label = () => matchLabel(query(), matches().length, index());
  const goTo = (i: number) => {
    const m = matches()[i];
    if (!m) return;
    setCurrent(i);
    if (!props.reveal(m.messageId)) return;
    const root = props.root();
    const el = [...(root?.querySelectorAll("[data-timeline] [data-message-id]") ?? [])].find((n) => n.getAttribute("data-message-id") === m.messageId);
    el?.scrollIntoView?.({ block: "center" });
  };
  const step = (delta: number) => {
    const n = matches().length;
    if (n === 0) return;
    goTo((index() + delta + n) % n);
  };
  const show = () => {
    if (!open()) {
      const a = document.activeElement;
      previous = a instanceof HTMLElement ? a : null;
      setOpen(true);
      props.onOpenChange?.(true);
    }
    queueMicrotask(() => {
      input?.focus();
      input?.select();
    });
  };
  const close = () => {
    apply.cancel();
    setOpen(false);
    setText("");
    setQuery("");
    setCurrent(0);
    props.onOpenChange?.(false);
    const back = previous;
    previous = null;
    if (back?.isConnected) back.focus();
  };
  onMount(() => {
    const root = props.root();
    if (!root) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === "f") {
        e.preventDefault();
        show();
      }
    };
    root.addEventListener("keydown", onKey);
    onCleanup(() => root.removeEventListener("keydown", onKey));
  });
  onCleanup(() => apply.cancel());
  // A new query starts at the first match; streaming updates to the same query keep the position.
  createEffect(
    on(query, () => {
      setCurrent(0);
      goTo(0);
    }, { defer: true }),
  );
  createEffect(() => {
    const list = matches();
    const at = open() ? index() : -1;
    highlightMatches(props.root(), list, list.length === 0 ? -1 : at, query());
  });
  onCleanup(() => highlightMatches(props.root(), [], -1));
  const onInputKey = (e: KeyboardEvent) => {
    if (e.key === "Enter") {
      e.preventDefault();
      step(e.shiftKey ? -1 : 1);
    }
  };
  return (
    <Show when={open()}>
      <div
        role="search"
        aria-label="Search conversation"
        data-session-search
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            close();
          }
        }}
        class="absolute end-6 top-2 z-10 flex items-center gap-1 rounded-lg border border-hairline bg-layer-1 p-1 text-foreground"
      >
        <Input
          ref={input}
          type="search"
          aria-label="Search in conversation"
          placeholder="Search"
          class="h-8 w-48"
          value={text()}
          onInput={(e) => {
            setText(e.currentTarget.value);
            apply(e.currentTarget.value);
          }}
          onKeyDown={onInputKey}
        />
        <span role="status" aria-live="polite" data-search-count class="min-w-16 px-1 text-center text-[12px] leading-4 text-muted-foreground">
          {label()}
        </span>
        <Button variant="ghost" size="sm" class="size-8 px-0" aria-label="Previous match" disabled={matches().length === 0} onClick={() => step(-1)}>
          <ChevronUp size={14} />
        </Button>
        <Button variant="ghost" size="sm" class="size-8 px-0" aria-label="Next match" disabled={matches().length === 0} onClick={() => step(1)}>
          <ChevronDown size={14} />
        </Button>
        <Button variant="ghost" size="sm" class="size-8 px-0" aria-label="Close search" onClick={close}>
          <X size={14} />
        </Button>
      </div>
    </Show>
  );
}
