export interface SpliceResult {
  text: string;
  caret: number;
}

export interface SpliceOptions {
  /** Add a space on a side when the adjacent character is not whitespace (voice dictation). */
  separate?: boolean;
}

const clamp = (n: number, max: number) => Math.min(Math.max(Number.isFinite(n) ? Math.trunc(n) : 0, 0), max);

/** Replace the [start, end) selection of `text` with `insert`; the caret lands after the inserted text. */
export function insertAtCaret(text: string, start: number, end: number, insert: string, opts: SpliceOptions = {}): SpliceResult {
  let a = clamp(start, text.length);
  let b = clamp(end, text.length);
  if (a > b) [a, b] = [b, a];
  const before = text.slice(0, a);
  const after = text.slice(b);
  let mid = insert;
  if (opts.separate && insert.length > 0) {
    if (before.length > 0 && !/\s$/.test(before) && !/^\s/.test(insert)) mid = ` ${mid}`;
    if (after.length > 0 && !/^\s/.test(after) && !/\s$/.test(insert)) mid = `${mid} `;
  }
  const lead = before + mid;
  return { text: lead + after, caret: lead.length };
}
