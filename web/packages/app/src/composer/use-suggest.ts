import { createEffect, createMemo, createSignal, on, onCleanup, type Accessor } from "solid-js";
import { activeMention, insertMention, moveActive } from "./logic/mention";
import { parseSlash } from "./logic/slash";
import { commandOptions, mentionOptions, optionId, type MentionPopupProps, type PopupOption } from "./mention-popup";
import type { Suggest } from "./suggest";

let counter = 0;

export interface SuggestState {
  /** True while the popup is showing; history and other key handlers must defer to it. */
  open: Accessor<boolean>;
  popup: Accessor<MentionPopupProps>;
  /** Id of the listbox, for aria-controls; undefined while closed */
  listId: Accessor<string | undefined>;
  /** Id of the active option, for aria-activedescendant; undefined while closed or empty */
  activeId: Accessor<string | undefined>;
  /** Tracks the caret; call from input, keyup, click and select events. */
  syncCaret: (el: HTMLTextAreaElement) => void;
  /** Handles ArrowUp/Down, Enter, Tab and Escape while the popup is open. True when the event was consumed. */
  onKeyDown: (e: KeyboardEvent) => boolean;
}

/**
 * State of the `@`/`/` popup for a text area. `/` shows commands while the text is `/` plus a word
 * and nothing else; `@` shows targets for the mention under the caret.
 */
export function createSuggestState(opts: {
  suggest: Accessor<Suggest | undefined>;
  text: Accessor<string>;
  setText: (text: string) => void;
  area: () => HTMLTextAreaElement | undefined;
}): SuggestState {
  const id = `mention-popup-${++counter}`;
  const [caret, setCaret] = createSignal(0);
  const [active, setActive] = createSignal(0);
  // The text at the time Escape was pressed; the popup stays closed until the text changes.
  const [dismissed, setDismissed] = createSignal<string | null>(null);
  const [loaded, setLoaded] = createSignal<{ options: PopupOption[]; errors: string[] }>({ options: [], errors: [] });
  const [loading, setLoading] = createSignal(false);

  const slash = createMemo(() => (opts.suggest() && /^\/\S*$/.test(opts.text()) ? parseSlash(opts.text(), caret()) : null));
  const mention = createMemo(() => (opts.suggest() && !slash() ? activeMention(opts.text(), caret()) : null));
  const wanted = createMemo(() => (dismissed() === opts.text() ? null : slash() ? "slash" : mention() ? "mention" : null));

  let seq = 0;
  createEffect(() => {
    const kind = wanted();
    const suggest = opts.suggest();
    const query = slash()?.query ?? mention()?.query ?? "";
    const n = ++seq;
    if (!kind || !suggest) {
      suggest?.closed?.();
      setLoaded({ options: [], errors: [] });
      setLoading(false);
      return;
    }
    setLoading(true);
    const done = (options: PopupOption[], errors: string[]) => {
      // A newer query or a closed popup supersedes this answer.
      if (n !== seq) return;
      setLoaded({ options, errors });
      setLoading(false);
    };
    if (kind === "slash") void suggest.commands().then((r) => done(commandOptions(r.commands, query), r.errors));
    else void suggest.mentions(query).then((r) => done(mentionOptions(r.targets), r.errors));
  });
  onCleanup(() => {
    seq++;
    opts.suggest()?.closed?.();
  });
  createEffect(on(() => loaded().options, () => setActive(0)));

  const open = () => wanted() !== null;
  const options = () => loaded().options;

  const pick = (index: number) => {
    const option = options()[index];
    const m = mention();
    const s = slash();
    if (!option) return;
    let next: { text: string; caret: number };
    if (option.target && m) {
      next = insertMention(opts.text(), m.start, caret(), option.target);
      opts.suggest()?.picked?.(option.target);
    } else if (option.command && s) {
      const insert = `/${option.command.name} `;
      next = { text: insert + opts.text().slice(1 + s.name.length).trimStart(), caret: insert.length };
    } else return;
    opts.setText(next.text);
    setCaret(next.caret);
    const el = opts.area();
    // The value is set by the text area binding; place the caret after it renders.
    queueMicrotask(() => {
      el?.focus();
      el?.setSelectionRange(next.caret, next.caret);
    });
  };

  return {
    open,
    listId: () => (open() ? id : undefined),
    activeId: () => (open() && options().length ? optionId(id, active()) : undefined),
    popup: () => ({
      id,
      options: options(),
      active: active(),
      errors: loaded().errors,
      loading: loading(),
      onPick: pick,
      onHover: setActive,
    }),
    syncCaret: (el) => setCaret(el.selectionStart ?? el.value.length),
    onKeyDown: (e) => {
      if (!open() || e.isComposing) return false;
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setDismissed(opts.text());
        return true;
      }
      const count = options().length;
      if (count === 0) return false;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        setActive((i) => moveActive(i, count, e.key === "ArrowDown" ? "down" : "up"));
        return true;
      }
      if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") {
        e.preventDefault();
        pick(active());
        return true;
      }
      return false;
    },
  };
}
