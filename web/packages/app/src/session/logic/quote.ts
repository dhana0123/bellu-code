export const QUOTE_LIMIT = 4000;

/** Cut a quote at 4000 characters and mark the cut with "…". */
export function truncateQuote(text: string): string {
  return text.length > QUOTE_LIMIT ? `${text.slice(0, QUOTE_LIMIT)}…` : text;
}

/** Each quote as "> "-prefixed lines followed by a blank line. Quotes empty after trimming are skipped. */
export function quoteBlock(quotes: string[]): string {
  return quotes
    .filter((q) => q.trim() !== "")
    .map((q) => `${truncateQuote(q).split("\n").map((l) => `> ${l}`).join("\n")}\n\n`)
    .join("");
}

/** Prompt text sent to the server: quote block followed by the typed text. */
export function composePrompt(quotes: string[], typed: string): string {
  return quoteBlock(quotes) + typed;
}
