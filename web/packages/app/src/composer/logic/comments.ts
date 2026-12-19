import { quoteBlock } from "../../session/logic/quote";

export const COMMENT_LIMIT = 500;
export const COMMENT_PREVIEW_LIMIT = 80;

export type QuoteWithComment = { text: string; comment: string };

/** Quote blocks in chip order, each followed by its non-blank comment; then the typed text. */
export function composeQuotes(quotes: QuoteWithComment[], typed: string): string {
  return (
    quotes
      .filter((q) => q.text.trim() !== "")
      .map((q) => quoteBlock([q.text]) + (q.comment.trim() === "" ? "" : `${q.comment}\n\n`))
      .join("") + typed
  );
}

/** At most 80 characters: the comment itself, or its first 79 characters plus "…". */
export function commentPreview(comment: string): string {
  return comment.length > COMMENT_PREVIEW_LIMIT ? `${comment.slice(0, COMMENT_PREVIEW_LIMIT - 1)}…` : comment;
}

/** Limit a comment to 500 characters. */
export function clampComment(text: string): string {
  return text.length > COMMENT_LIMIT ? text.slice(0, COMMENT_LIMIT) : text;
}
