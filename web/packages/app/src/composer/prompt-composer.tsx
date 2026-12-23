import { cn, Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from "@bellucode/ui";
import { ArrowUp, AudioLines, ChevronUp, Mic, Plus, Square } from "lucide-solid";
import { createEffect, createSignal, For, on, onCleanup, Show, type JSX } from "solid-js";
import { AttachmentChip } from "./attachment-chip";
import { DropZone } from "./drop-zone";
import { attachmentsReducer, classifyFile, type AttachmentsState } from "./logic/attachments";
import { createDictation } from "./logic/voice";
import { desktop } from "../desktop";
import { insertAtCaret } from "./logic/splice";
import { sharedHistory } from "./logic/shared-history";
import { MentionPopup } from "./mention-popup";
import type { Suggest } from "./suggest";
import { createSuggestState } from "./use-suggest";
const ICON_BUTTON =
  "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";
const CHIP =
  "inline-flex h-6 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 " +
  "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

export interface PromptComposerProps {
  placeholder?: string;
  modelLabel?: string;
  /** Grows from one line to this many before scrolling. */
  maxRows?: number;
  ref?: (el: HTMLTextAreaElement) => void;
  class?: string;
  /**
   * When set, Enter and the send button call it; resolve true to clear the box.
   * `queue` is true for Mod+Enter (Cmd or Ctrl), which asks to queue the prompt behind a running turn.
   */
  onSubmit?: (text: string, options: { queue: boolean; files: File[] }) => Promise<boolean> | boolean;
  /** While true a stop button is shown; sending stays available once there is text. */
  busy?: boolean;
  onStop?: () => void;
  /** Replaces the model chip, e.g. with a model picker, or a link when no model is available. */
  modelSlot?: JSX.Element;
  /** Leaves the model chip out of the box; the caller shows its pickers under the box. */
  hideModel?: boolean;
  /** Shown after the attach button, e.g. an agent picker. */
  agentSlot?: JSX.Element;
  /** Disables sending (Enter and the send button) while true. */
  sendDisabled?: boolean;
  /** Receives a function that replaces the text in the box, e.g. with an undone prompt. */
  draftRef?: (set: (text: string) => void) => void;
  /** Called whenever the box text changes, including programmatic changes. Never receives interim voice text. */
  onTextChange?: (text: string) => void;
  /** One row: attach, text, pickers, voice and send side by side. Used under an existing conversation. */
  compact?: boolean;
  /**
   * Content of the panel the plus button opens, above the box at its width. `close` closes it and
   * `insert` puts text at the start of the box.
   */
  /** Sources for the `@` and `/` popup; without it typing those characters does nothing special. */
  suggest?: Suggest;
  /** Receives a function that tells whether the popup is open, so history keys can defer to it. */
  popupOpenRef?: (isOpen: () => boolean) => void;
  menu?: (close: () => void, insert: (text: string) => void, attach: (files: File[]) => void) => JSX.Element;
}

/**
 * Prompt box: text area on top, a footer with attach, model, voice and send.
 * The send button shows a voice-mode glyph while empty and an arrow once there is text.
 */
export function PromptComposer(props: PromptComposerProps) {
  const [text, setText] = createSignal("");
  const [menuOpen, setMenuOpen] = createSignal(false);
  // Attached files by attachment id; the reducer state holds the list and the inline error.
  const [attached, setAttached] = createSignal<{ id: string; file: File }[]>([]);
  const [attState, setAttState] = createSignal<AttachmentsState>({ list: [], error: null });
  let attSeq = 0;
  const addFiles = (files: File[]) => {
    let state = attState();
    const added: { id: string; file: File }[] = [];
    for (const file of files) {
      const id = `att-${++attSeq}`;
      const next = attachmentsReducer(state, { type: "add", attachment: { id, name: file.name, kind: classifyFile(file), size: file.size } });
      if (next.list.length > state.list.length) added.push({ id, file });
      state = next;
    }
    setAttState(state);
    setAttached((cur) => [...cur, ...added]);
  };
  const removeFile = (id: string) => {
    setAttState((s) => attachmentsReducer(s, { type: "remove", id }));
    setAttached((cur) => cur.filter((a) => a.id !== id));
  };
  const attachmentRow = () => (
    <Show when={attached().length > 0 || attState().error}>
      <div data-attachments class="flex flex-wrap items-center gap-1 px-2 pt-2">
        <For each={attached()}>{(a) => <AttachmentChip file={a.file} onRemove={() => removeFile(a.id)} />}</For>
        <Show when={attState().error}>
          {(msg) => (
            <span role="alert" data-attachment-error class="text-[12px] leading-4 text-danger">
              {msg()}
            </span>
          )}
        </Show>
      </div>
    </Show>
  );
  let area: HTMLTextAreaElement | undefined;
  props.draftRef?.(setText);
  createEffect(on(text, (t) => props.onTextChange?.(t), { defer: true }));
  const sg = createSuggestState({ suggest: () => props.suggest, text, setText, area: () => area });
  props.popupOpenRef?.(sg.open);
  const [listening, setListening] = createSignal(false);
  const [interim, setInterim] = createSignal("");
  const [dictError, setDictError] = createSignal("");
  // The desktop app has no speech service, so voice input is offered only in a browser.
  const voice = !desktop();
  const dictation = !voice ? undefined : createDictation({
    onFinal: (t) => {
      const cur = text();
      const r = insertAtCaret(cur, area?.selectionStart ?? cur.length, area?.selectionEnd ?? cur.length, t, { separate: true });
      setText(r.text);
      queueMicrotask(() => area?.setSelectionRange(r.caret, r.caret));
    },
    onInterim: setInterim,
    onError: (e) => setDictError(`Dictation error: ${e}`),
    onEnd: () => setListening(false),
  });
  onCleanup(() => dictation?.stop());
  const toggleDictation = () => {
    if (!dictation) return;
    if (dictation.active()) return dictation.stop();
    setDictError("");
    dictation.start();
    setListening(dictation.active());
  };
  const rows = () => Math.min(props.maxRows ?? 8, Math.max(1, text().split("\n").length));
  // The box grows with its content, wrapped lines included, up to the max-h of the textarea, then scrolls.
  // Compact box: one row while the text fits on one line. Once it wraps or has a newline the text
  // takes the full width on top and the buttons move to a row under it. It goes back to one row only
  // when the text is clearly shorter again, so the layout does not flip back and forth at the edge.
  const [stacked, setStacked] = createSignal(false);
  let stackedAt = 0;
  const fit = () => {
    if (!area) return;
    const t = text();
    if (props.compact) {
      if (!stacked() && (t.includes("\n") || (area.scrollHeight > 0 && area.scrollHeight > area.clientHeight + 4))) {
        stackedAt = t.length;
        setStacked(true);
      } else if (stacked() && !t.includes("\n") && (t.length === 0 || t.length < stackedAt * 0.8)) {
        setStacked(false);
      }
    }
    if (!area.scrollHeight) return;
    area.style.height = "auto";
    area.style.height = `${Math.min(area.scrollHeight, 200)}px`;
  };
  createEffect(on(text, () => queueMicrotask(fit)));
  // The width changes with the layout, so the height is measured again.
  createEffect(on(stacked, () => queueMicrotask(fit), { defer: true }));
  const hasText = () => text().trim().length > 0;
  const submit = async (queue = false) => {
    if (!props.onSubmit || !hasText() || props.sendDisabled) return;
    if (await props.onSubmit(text().trim(), { queue, files: attached().map((a) => a.file) })) {
      sharedHistory().push(text().trim());
      setText("");
      setAttached([]);
      setAttState({ list: [], error: null });
    }
  };

  const input = () => (
    <textarea
        ref={(el) => {
          area = el;
          props.ref?.(el);
        }}
        rows={rows()}
        value={text()}
        onInput={(e) => {
          sharedHistory().reset();
          setText(e.currentTarget.value);
          sg.syncCaret(e.currentTarget);
        }}
        onKeyUp={(e) => sg.syncCaret(e.currentTarget)}
        onClick={(e) => sg.syncCaret(e.currentTarget)}
        aria-autocomplete={props.suggest ? "list" : undefined}
        aria-controls={sg.listId()}
        aria-activedescendant={sg.activeId()}
        onPaste={(e) => {
          const files = Array.from(e.clipboardData?.files ?? []);
          if (files.length === 0) return;
          e.preventDefault();
          addFiles(files);
        }}
        onKeyDown={(e) => {
          if (sg.onKeyDown(e)) return;
          if ((e.key === "ArrowUp" || e.key === "ArrowDown") && !sg.open() && !e.shiftKey && !e.altKey && !e.metaKey && !e.ctrlKey && !e.isComposing) {
            const el = e.currentTarget;
            const up = e.key === "ArrowUp";
            const collapsed = el.selectionStart === el.selectionEnd;
            if (collapsed && (up ? el.selectionStart === 0 : el.selectionStart === el.value.length)) {
              const before = text();
              const next = sharedHistory().step(up ? "up" : "down", before);
              if (next !== before || sharedHistory().state().stash !== null) {
                e.preventDefault();
                setText(next);
                const caret = up ? 0 : next.length;
                queueMicrotask(() => area?.setSelectionRange(caret, caret));
              }
              return;
            }
          }
          if (e.key === "Enter" && !e.shiftKey && !e.isComposing && props.onSubmit) {
            e.preventDefault();
            void submit(e.metaKey || e.ctrlKey);
          }
        }}
        aria-label="Prompt"
        placeholder={props.placeholder ?? "Plan, build, / for skills, @ for context"}
        class={cn(
          "max-h-[200px] w-full resize-none bg-transparent text-[13px] leading-5 text-foreground outline-none placeholder:text-muted-foreground",
          props.compact ? cn("min-h-[36px] min-w-0 py-2", stacked() ? "order-first basis-full px-2.5" : "flex-1 px-2") : "min-h-[44px] px-3 pt-3 pb-2",
        )}
      />
  );
  const plusClass = cn(ICON_BUTTON, "size-6 rounded-md bg-layer-3 data-[expanded]:bg-hover data-[expanded]:text-foreground");
  const attach = () => (
    <Show
      when={props.menu}
      fallback={
        <button type="button" aria-label="Add context" class={plusClass}>
          <Plus size={14} />
        </button>
      }
    >
      <PopoverTrigger aria-label="Add context" class={plusClass}>
        <Plus size={14} class={cn("transition-transform duration-150", menuOpen() && "rotate-45")} />
      </PopoverTrigger>
    </Show>
  );
  const actions = () => (
    <>
        <Show when={!props.hideModel}>
        <Show
          when={props.modelSlot}
          fallback={
            <button type="button" data-model-chip class={CHIP}>
              {props.modelLabel ?? "Default model"}
              <ChevronUp size={12} class="text-icon-muted" />
            </button>
          }
        >
          {props.modelSlot}
        </Show>
        </Show>
        <Show when={dictation}>
          <Show when={dictError()}>
            <span role="alert" class="max-w-[140px] truncate text-[12px] text-danger">{dictError()}</span>
          </Show>
          <Show when={interim()}>
            <span data-dictation-interim class="max-w-[140px] truncate text-[12px] text-muted-foreground">{interim()}</span>
          </Show>
          <button
            type="button"
            aria-label="Dictate"
            aria-pressed={listening()}
            onClick={toggleDictation}
            class={cn(ICON_BUTTON, listening() && "bg-hover text-foreground")}
          >
            <Mic size={15} />
          </button>
        </Show>
        <Show when={props.busy}>
          <button
            type="button"
            aria-label="Stop"
            onClick={() => props.onStop?.()}
            class={cn(
              "inline-flex size-7 shrink-0 items-center justify-center rounded-md transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              // With text the send button is the main action and Stop steps back.
              hasText() ? "bg-layer-3 text-foreground hover:bg-hover" : "bg-foreground text-background hover:opacity-90",
            )}
          >
            <Square size={11} class="fill-current" />
          </button>
        </Show>
        <Show when={!props.busy || hasText()}>
          <button
            type="button"
            aria-label={hasText() || !voice ? "Send" : "Voice mode"}
            disabled={props.sendDisabled}
            onClick={() => void submit()}
            class="inline-flex size-7 shrink-0 items-center justify-center rounded-md bg-foreground text-background transition-opacity duration-120 hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-40"
          >
            <Show when={hasText() || !voice} fallback={<AudioLines size={15} />}>
              <ArrowUp size={16} />
            </Show>
          </button>
        </Show>
    </>
  );

  const box = () => (
    <DropZone onFiles={addFiles}>
      <Show when={props.compact}>{attachmentRow()}</Show>
    <div
      data-component="prompt-composer"
      data-compact={props.compact ? "" : undefined}
      class={cn(
        "rounded-lg border border-hairline bg-layer-1 transition-colors duration-120 focus-within:border-hairline-strong",
        props.compact ? "flex flex-wrap items-end gap-1 px-1.5 py-1 shadow-float" : "flex flex-col",
        props.class,
      )}
    >
      <Show when={sg.open()}>
        <MentionPopup {...sg.popup()} />
      </Show>
      <Show
        when={props.compact}
        fallback={
          <>
            {attachmentRow()}
            {input()}
            <div class="flex items-center gap-1 px-2 pb-2">
              {attach()}
              {props.agentSlot}
              <span class="flex-1" />
              {actions()}
            </div>
          </>
        }
      >
        {/* One row: attach, the text (grows upward), voice and send; buttons stay on the last line. */}
        <div class="flex shrink-0 items-center gap-0.5 py-1.5">
          {attach()}
          {props.agentSlot}
        </div>
        {input()}
        <Show when={stacked()}>
          <span class="flex-1" />
        </Show>
        <div class="flex shrink-0 items-center gap-1 py-1">{actions()}</div>
      </Show>
    </div>
    </DropZone>
  );
  return (
    <Show when={props.menu} fallback={box()}>
      {(menu) => (
        <Popover open={menuOpen()} onOpenChange={setMenuOpen} placement="top-start" gutter={8} flip slide>
          <PopoverAnchor>{box()}</PopoverAnchor>
          {/* A menu width, like the composer's other dropdowns, not the width of the whole prompt box. */}
          <PopoverContent class="w-80 max-w-[calc(100vw-2rem)] rounded-lg border border-hairline bg-layer-2 p-1 text-foreground shadow-float">{menu()(
              () => setMenuOpen(false),
              (t) => {
                setText((cur) => (cur.startsWith(t) ? cur : t + cur));
                queueMicrotask(() => area?.focus());
              },
              addFiles,
            )}</PopoverContent>
        </Popover>
      )}
    </Show>
  );
}