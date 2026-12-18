import type { Event, Item, QuestionRequest } from "@bellucode/client";

/** Longest typed answer or dismissal note the server accepts, in characters. */
export const MAX_ANSWER = 4000;

/** What the user has picked and typed for one item. */
export type ItemDraft = { selected: readonly string[]; typed: string };

export const emptyDraft = (): ItemDraft => ({ selected: [], typed: "" });

/** Pending questions of one session, in arrival order. */
export function questionsFor(all: readonly QuestionRequest[], sessionId: string): QuestionRequest[] {
  return all.filter((q) => q.session_id === sessionId);
}

/**
 * Applies a question event to the pending questions of one session. Events of other sessions and
 * other types return the list unchanged (same reference).
 */
export function applyQuestionEvent(list: readonly QuestionRequest[], sessionId: string, event: Event): readonly QuestionRequest[] {
  switch (event.type) {
    case "question.asked":
      if (event.data.session_id !== sessionId || list.some((q) => q.id === event.data.id)) return list;
      return [...list, event.data];
    case "question.replied":
      return list.some((q) => q.id === event.data.id) ? dropQuestion(list, event.data.id) : list;
    default:
      return list;
  }
}

/** Removes a question by id. */
export function dropQuestion(list: readonly QuestionRequest[], id: string): QuestionRequest[] {
  return list.filter((q) => q.id !== id);
}

/** The items of a request; a null list from the server reads as none. */
export const itemsOf = (q: QuestionRequest): Item[] => q.items ?? [];

/**
 * Picks or unpicks an option. A single-choice item holds at most one pick and choosing an option
 * clears the typed answer; a multiple-choice item toggles the label.
 */
export function pickOption(draft: ItemDraft, label: string, multiple: boolean): ItemDraft {
  if (!multiple) return { selected: [label], typed: "" };
  const on = draft.selected.includes(label);
  return { ...draft, selected: on ? draft.selected.filter((l) => l !== label) : [...draft.selected, label] };
}

/** Sets the typed answer. On a single-choice item typing replaces the picked option. */
export function typeAnswer(draft: ItemDraft, text: string, multiple: boolean): ItemDraft {
  const typed = text.slice(0, MAX_ANSWER);
  return multiple || !typed.trim() ? { ...draft, typed } : { selected: [], typed };
}

/** The answer list of one item: picked labels in option order, then the trimmed typed text. */
export function answerFor(item: Item, draft: ItemDraft | undefined): string[] {
  if (!draft) return [];
  const labels = (item.options ?? []).map((o) => o.label).filter((l) => draft.selected.includes(l));
  const typed = draft.typed.trim();
  const out = item.multiple ? labels : labels.slice(0, 1);
  return typed && !out.includes(typed) ? (item.multiple ? [...out, typed] : [typed]) : out;
}

/** One answer list per item, in item order; an empty list leaves the item unanswered. */
export function buildAnswers(items: readonly Item[], drafts: readonly (ItemDraft | undefined)[]): string[][] {
  return items.map((item, i) => answerFor(item, drafts[i]));
}

/** A reply needs at least one answered item. */
export function canSend(answers: readonly (readonly string[])[]): boolean {
  return answers.some((a) => a.length > 0);
}

/** Title of the dock for a request kind. */
export function questionTitle(kind: string): string {
  return kind === "websearch" ? "Web search" : "Question";
}
