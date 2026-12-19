import { Input } from "@bellucode/ui";
import { Quote, X } from "lucide-solid";
import { Show } from "solid-js";
import { clampComment, COMMENT_LIMIT, commentPreview } from "./logic/comments";
export const QUOTE_PREVIEW = 120;
/** Single-line preview of a quote, cut at 120 characters. */
export function quotePreview(text: string): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > QUOTE_PREVIEW ? `${flat.slice(0, QUOTE_PREVIEW)}…` : flat;
}
/** One quoted passage waiting to be sent with the next prompt, with an optional comment. */
export function QuoteChip(props: {
  text: string;
  comment?: string;
  onComment?: (comment: string) => void;
  onRemove: () => void;
}) {
  const comment = () => props.comment ?? "";
  return (
    <div data-quote-chip title={props.text} class="flex min-w-0 flex-col gap-1 rounded-md border border-border bg-muted px-2 py-1 text-[12px] leading-4 text-muted-foreground">
      <div class="flex min-w-0 items-center gap-1.5">
        <Quote size={12} class="shrink-0 text-icon-muted" aria-hidden="true" />
        <span class="min-w-0 flex-1 truncate">{quotePreview(props.text)}</span>
        <button
          type="button"
          aria-label="Remove quote"
          onClick={() => props.onRemove()}
          class="inline-flex size-5 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <X size={12} />
        </button>
      </div>
      <Show when={props.onComment}>
        <div class="flex items-center gap-1.5">
          <Input
            aria-label="Quote comment"
            placeholder="Add a comment"
            maxLength={COMMENT_LIMIT}
            value={comment()}
            onInput={(e) => props.onComment?.(clampComment(e.currentTarget.value))}
          />
          <span data-quote-comment-count class="shrink-0 tabular-nums">
            {comment().length}/{COMMENT_LIMIT}
          </span>
        </div>
        <Show when={comment().trim() !== ""}>
          <span data-quote-comment-preview class="min-w-0 truncate text-foreground">
            {commentPreview(comment())}
          </span>
        </Show>
      </Show>
    </div>
  );
}
