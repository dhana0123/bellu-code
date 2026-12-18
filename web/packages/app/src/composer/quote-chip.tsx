import { Quote, X } from "lucide-solid";
export const QUOTE_PREVIEW = 120;
/** Single-line preview of a quote, cut at 120 characters. */
export function quotePreview(text: string): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > QUOTE_PREVIEW ? `${flat.slice(0, QUOTE_PREVIEW)}…` : flat;
}
/** One quoted passage waiting to be sent with the next prompt. */
export function QuoteChip(props: { text: string; onRemove: () => void }) {
  return (
    <div
      data-quote-chip
      title={props.text}
      class="flex min-w-0 items-center gap-1.5 rounded-md border border-border bg-muted px-2 py-1 text-[12px] leading-4 text-muted-foreground"
    >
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
  );
}
