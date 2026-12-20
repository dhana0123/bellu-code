import type { Message, Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { createEffect, createMemo, createSignal, For, on, onCleanup, Show } from "solid-js";
import { activeMark, marksFor, sampleMarks, type NavMark } from "./logic/navigator";

/** Most marks drawn in the column (Req 14.11). */
const MAX_MARKS = 24;
/** Changed-file paths listed on the card before "+N more" (Req 14.3). */
const FILES_MAX = 5;

export interface NavigatorProps {
  messages: readonly Message[];
  parts: Record<string, Part[]>;
  hidden?: ReadonlySet<string>;
  /** Grows the render window so the message's turn is mounted; false when the message is unknown. */
  reveal: (messageId: string) => boolean;
  /** Extra classes, e.g. to float the column over the timeline. */
  class?: string;
}

/** Fixed column of prompt marks beside the timeline (Req 14). */
export function Navigator(props: NavigatorProps) {
  let nav: HTMLElement | undefined;
  const marks = createMemo(() => marksFor(props.messages, props.parts, props.hidden));
  const [top, setTop] = createSignal<string | null>(null);
  const shown = createMemo(() => sampleMarks(marks(), top(), MAX_MARKS));
  const active = createMemo(() => activeMark(marks(), top()));
  const scroller = () => nav?.parentElement?.querySelector<HTMLElement>("[data-timeline]") ?? null;
  const article = (id: string) =>
    [...(scroller()?.querySelectorAll<HTMLElement>("article[data-message-id]") ?? [])].find((el) => el.dataset.messageId === id) ?? null;

  // Track which user messages are in view, or above it, to find the one the reader is at (Req 14.5, 14.6).
  createEffect(
    on(
      () => marks().map((m) => m.messageId).join("\0"),
      () => {
        if (typeof IntersectionObserver === "undefined") return;
        const root = scroller();
        if (!root) return;
        const ids = marks().map((m) => m.messageId);
        const seen = new Map<string, "in" | "above" | "below">();
        const pick = () => {
          const inView = ids.find((id) => seen.get(id) === "in");
          if (inView) return setTop(inView);
          const above = ids.filter((id) => seen.get(id) === "above").at(-1);
          if (above) setTop(above);
        };
        const io = new IntersectionObserver(
          (entries) => {
            for (const e of entries) {
              const id = (e.target as HTMLElement).dataset.messageId;
              if (!id) continue;
              seen.set(id, e.isIntersecting ? "in" : e.boundingClientRect.top < (e.rootBounds?.top ?? 0) ? "above" : "below");
            }
            pick();
          },
          { root },
        );
        const watch = () => {
          for (const id of ids) {
            const el = article(id);
            if (el && !watched.has(el)) {
              watched.add(el);
              io.observe(el);
            }
          }
        };
        const watched = new WeakSet<Element>();
        watch();
        // Turns mount as the render window grows.
        const mo = typeof MutationObserver === "undefined" ? undefined : new MutationObserver(watch);
        mo?.observe(root, { childList: true, subtree: true });
        onCleanup(() => {
          io.disconnect();
          mo?.disconnect();
        });
      },
    ),
  );

  const go = (id: string) => {
    if (!props.reveal(id)) return;
    // The window grows synchronously; the article exists by the next frame.
    const land = () => {
      const el = article(id);
      if (!el) return;
      el.scrollIntoView({ block: "start" });
      el.focus({ preventScroll: true });
      setTop(id);
    };
    if (typeof requestAnimationFrame === "function") requestAnimationFrame(land);
    else queueMicrotask(land);
  };

  return (
    <Show when={marks().length >= 2} fallback={<nav ref={nav} aria-label="Prompts" class="hidden" hidden />}>
      <nav
        ref={nav}
        aria-label="Prompts"
        data-navigator
        class={cn("hidden w-6 shrink-0 flex-col items-center justify-center gap-1.5 py-6 lg:flex", props.class)}
      >
        <For each={shown()}>{(m) => <Mark mark={m} current={active() === m.messageId} onGo={go} />}</For>
      </nav>
    </Show>
  );
}

function Mark(props: { mark: NavMark; current: boolean; onGo: (id: string) => void }) {
  const files = () => props.mark.changedFiles;
  return (
    <div class="group relative flex h-3 w-full items-center justify-center">
      <button
        type="button"
        data-nav-mark={props.mark.messageId}
        aria-current={props.current ? "true" : undefined}
        aria-label={props.mark.prompt.slice(0, 60) || "Prompt"}
        onClick={() => props.onGo(props.mark.messageId)}
        class="flex h-3 w-full items-center justify-center rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <span class={cn("h-0.5 rounded-md transition-all duration-120", props.current ? "w-4 bg-foreground" : "w-2.5 bg-icon-muted group-hover:bg-foreground")} />
      </button>
      <div
        data-nav-card
        role="tooltip"
        class="pointer-events-none absolute right-full top-1/2 z-20 mr-2 hidden w-64 -translate-y-1/2 flex-col gap-1.5 rounded-lg border border-hairline bg-layer-2 p-2.5 text-[12px] leading-4 text-foreground shadow-float group-focus-within:flex group-hover:flex"
      >
        <p class="whitespace-pre-wrap break-words">{props.mark.prompt || "(no text)"}</p>
        <Show when={files().length > 0}>
          <ul class="flex flex-col gap-0.5 text-muted-foreground">
            <For each={files().slice(0, FILES_MAX)}>{(f) => <li class="truncate">{f}</li>}</For>
            <Show when={files().length > FILES_MAX}>
              <li>+{files().length - FILES_MAX} more</li>
            </Show>
          </ul>
        </Show>
      </div>
    </div>
  );
}
