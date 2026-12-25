import { createRenderEffect, createSignal, onCleanup, untrack, type Accessor } from "solid-js";

export const IMMEDIATE = 512;
export const INTERVAL_MS = 24;
export const MIN_SLICE = 8;
export const MAX_SLICE = 256;

const WHITESPACE = /\s/;

function isHighSurrogate(code: number): boolean {
  return code >= 0xd800 && code <= 0xdbff;
}

/**
 * Next displayed length given the received text and the length shown so far.
 * A backlog at or below IMMEDIATE (or a text shorter than what was shown)
 * returns the full length. Otherwise the result is strictly greater than
 * `shown`, at most `text.length`, ends on a word boundary when one exists in
 * the slice range, and never splits a surrogate pair.
 */
export function nextLength(text: string, shown: number): number {
  const total = text.length;
  const backlog = total - shown;
  if (shown > total || backlog <= IMMEDIATE) return total;

  const slice = Math.min(MAX_SLICE, Math.max(MIN_SLICE, Math.ceil(backlog / 8)));
  const limit = Math.min(total, shown + slice);

  const window = text.slice(shown + 1, limit + 1);
  for (let k = window.length - 1; k >= 0; k--) {
    if (WHITESPACE.test(window[k])) return shown + 1 + k;
  }

  if (limit < total && isHighSurrogate(text.charCodeAt(limit - 1))) return limit + 1;
  return limit;
}

/**
 * Reveals streaming text progressively when a large backlog arrives.
 * Not streaming: the full text. Streaming with a small backlog: the full text.
 */
export function createPacedText(text: Accessor<string>, streaming: Accessor<boolean>): Accessor<string> {
  const [shown, setShown] = createSignal(streaming() ? 0 : text().length);
  let timer: ReturnType<typeof setTimeout> | undefined;

  const clear = () => {
    if (timer === undefined) return;
    clearTimeout(timer);
    timer = undefined;
  };

  const tick = () => {
    timer = undefined;
    const value = untrack(text);
    const next = nextLength(value, untrack(shown));
    setShown(next);
    if (next < value.length && value.length - next > IMMEDIATE) {
      timer = setTimeout(tick, INTERVAL_MS);
    } else if (next < value.length) {
      setShown(value.length);
    }
  };

  createRenderEffect(() => {
    const value = text();
    if (!streaming()) {
      clear();
      setShown(value.length);
      return;
    }
    const current = untrack(shown);
    if (current > value.length || value.length - current <= IMMEDIATE) {
      clear();
      setShown(value.length);
      return;
    }
    if (timer === undefined) timer = setTimeout(tick, INTERVAL_MS);
  });

  onCleanup(clear);

  return () => {
    const value = text();
    if (!streaming()) return value;
    return value.slice(0, shown());
  };
}
