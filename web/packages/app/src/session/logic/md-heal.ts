/**
 * Makes a half-written streaming tail block renderable: closes open inline markers,
 * hides a dangling link URL and holds bare block markers back. Pure and synchronous.
 *
 * The fence check is local on purpose. `markdown-view.tsx` imports this module, so importing
 * `hasOpenFence` from there would create a cycle.
 */

const BARE_BLOCK_MARKER = /^(?:[-*+]|\d+[.)]|#{1,6}|>)$/;
const DANGLING_LINK = /\[([^\]]*)\]\([^)]*$/;
const WORD_CHAR = /[\p{L}\p{N}]/u;

function hasOpenFence(text: string): boolean {
  let open: { ch: string; len: number } | null = null;
  for (const line of text.split("\n")) {
    const m = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
    if (!m) continue;
    const run = m[1]!;
    if (!open) {
      if (run[0] === "`" && m[2]!.includes("`")) continue;
      open = { ch: run[0]!, len: run.length };
    } else if (run[0] === open.ch && run.length >= open.len && m[2]!.trim() === "") open = null;
  }
  return open !== null;
}

/** True when an unbalanced `$$` or `$` appears outside code spans and escapes. */
function hasOpenMath(text: string): boolean {
  const plain = text
    .replace(/\\[\s\S]/g, "  ")
    .replace(/(`+)[^`][\s\S]*?\1(?!`)/g, " ");
  const display = plain.split("$$").length - 1;
  if (display % 2 === 1) return true;
  const singles = plain.replace(/\$\$/g, "  ").split("$").length - 1;
  return singles % 2 === 1;
}

function isWord(ch: string | undefined): boolean {
  return ch !== undefined && ch !== "" && WORD_CHAR.test(ch);
}

function isSpace(ch: string | undefined): boolean {
  return ch === undefined || /\s/.test(ch);
}

/** Index just past the run of `ch` that starts at `i`. */
function runEnd(s: string, i: number): number {
  let j = i;
  while (s[j] === s[i]) j++;
  return j;
}

/** Start index of the next backtick run of exactly `len` characters at or after `from`, or -1. */
function findTickRun(s: string, from: number, len: number): number {
  let i = from;
  while (i < s.length) {
    if (s[i] !== "`") {
      i++;
      continue;
    }
    const end = runEnd(s, i);
    if (end - i === len) return i;
    i = end;
  }
  return -1;
}

/** Scans one paragraph and returns it with open markers closed and a content-less trailing opener removed. */
function healInline(text: string): string {
  const stack: string[] = [];
  let cut = -1;
  let i = 0;
  while (i < text.length) {
    const ch = text[i]!;
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (ch === "$") {
      // Math is balanced here (checked by the caller); skip a whole span so its markers do not count.
      const len = text[i + 1] === "$" ? 2 : 1;
      const close = text.indexOf("$".repeat(len), i + len);
      i = close === -1 ? i + len : close + len;
      continue;
    }
    if (ch === "`") {
      const end = runEnd(text, i);
      const len = end - i;
      const close = findTickRun(text, end, len);
      if (close !== -1) {
        i = close + len;
        continue;
      }
      if (text.slice(end).trim() === "") cut = i;
      else stack.push("`".repeat(len));
      break; // everything after an open code span is code
    }
    if (ch === "*" || ch === "_" || ch === "~") {
      const end = runEnd(text, i);
      let n = end - i;
      const prev = text[i - 1];
      const next = text[end];
      const atEnd = text.slice(end).trim() === "";
      if (ch === "~") {
        if (n < 2) {
          i = end;
          continue;
        }
        if (stack[stack.length - 1] === "~~" && !isSpace(prev)) stack.pop();
        else if (!isSpace(next)) stack.push("~~");
        else if (atEnd) cut = i;
        i = end;
        continue;
      }
      if (ch === "_" && isWord(prev) && isWord(next)) {
        i = end;
        continue;
      }
      const startRun = i;
      const canClose = !isSpace(prev);
      while (n > 0) {
        const top = stack[stack.length - 1];
        if (top === ch.repeat(2) && n >= 2 && canClose) {
          stack.pop();
          n -= 2;
        } else if (top === ch && canClose) {
          stack.pop();
          n -= 1;
        } else if (!isSpace(next)) {
          const take = n >= 2 ? 2 : 1;
          stack.push(ch.repeat(take));
          n -= take;
        } else {
          if (atEnd) cut = startRun;
          break;
        }
      }
      i = end;
      continue;
    }
    i++;
  }
  let out = text;
  if (cut !== -1) out = text.slice(0, cut).trimEnd();
  for (let k = stack.length - 1; k >= 0; k--) out += stack[k];
  return out;
}

export function healBlock(block: string): string {
  if (hasOpenFence(block) || hasOpenMath(block)) return block;
  if (BARE_BLOCK_MARKER.test(block.trim())) return "";

  const text = block.replace(DANGLING_LINK, "$1");
  const sep = /\n[ \t]*\n(?![\s\S]*\n[ \t]*\n)/.exec(text);
  const start = sep ? sep.index + sep[0].length : 0;
  return text.slice(0, start) + healInline(text.slice(start));
}
