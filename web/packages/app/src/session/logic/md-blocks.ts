/**
 * Markdown block splitting for streamed text. `splitBlocks` divides source into top-level blocks so each can
 * render independently. The join invariant `splitBlocks(t).join("") === t` always holds; boundary choices
 * are best effort and never affect the text itself.
 */

type Kind = "para" | "list" | "table" | "quote" | "heading" | "other";

const FENCE = /^ {0,3}(`{3,}|~{3,})(.*)$/;
const HEADING = /^ {0,3}#{1,6}(\s|$)/;
const RULE = /^ {0,3}([-*_])(?:[ \t]*\1){2,}[ \t]*$/;
const SETEXT = /^ {0,3}(?:=+|-+)[ \t]*$/;
const MARKER = /^ {0,3}(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)/;
const QUOTE = /^ {0,3}>/;
const DELIMITER = /^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/;
const REF_DEF = /^ {0,3}\[([^\]]+)\]:\s*\S+.*$/;
const REF_USE = /\]\[|\[[^\]]+\](?!\(|:)/;

type Fence = { ch: string; len: number };

/** Returns the new fence state after reading one line (same rules as `hasOpenFence`). */
function stepFence(open: Fence | null, line: string): Fence | null {
  const m = FENCE.exec(line);
  if (!m) return open;
  const run = m[1]!;
  if (!open) {
    if (run[0] === "`" && m[2]!.includes("`")) return open;
    return { ch: run[0]!, len: run.length };
  }
  if (run[0] === open.ch && run.length >= open.len && m[2]!.trim() === "") return null;
  return open;
}

/** True when a `$$` line opens a math section that is not closed on the same line. */
function opensMath(line: string): boolean {
  const t = line.trim();
  return t.startsWith("$$") && !t.slice(2).includes("$$");
}

function strip(line: string): string {
  return line.replace(/\r?\n$/, "");
}

/** Splits markdown into top-level blocks. Invariant: blocks.join("") === text. */
export function splitBlocks(text: string): string[] {
  if (text === "") return [];
  try {
    const lines = text.match(/[^\n]*\n|[^\n]+$/g) ?? [text];
    const blocks: string[] = [];
    let cur: string[] = [];
    let kind: Kind = "other";
    let ended = false; // current block already saw a blank line
    let fence: Fence | null = null;
    let math = false;

    const flush = () => {
      if (cur.length) blocks.push(cur.join(""));
      cur = [];
      ended = false;
    };

    const classify = (i: number): Kind => {
      const s = strip(lines[i]!);
      if (HEADING.test(s) || RULE.test(s)) return "heading";
      if (MARKER.test(s)) return "list";
      if (QUOTE.test(s)) return "quote";
      if (s.includes("|") && i + 1 < lines.length && DELIMITER.test(strip(lines[i + 1]!)) && strip(lines[i + 1]!).includes("-"))
        return "table";
      return "para";
    };

    for (let i = 0; i < lines.length; i++) {
      const raw = lines[i]!;
      const line = strip(raw);

      if (fence) {
        cur.push(raw);
        fence = stepFence(fence, line);
        continue;
      }
      if (math) {
        cur.push(raw);
        if (line.includes("$$")) math = false;
        continue;
      }

      if (line.trim() === "") {
        cur.push(raw);
        ended = true;
        continue;
      }

      const indented = /^[ \t]{2,}\S/.test(line);
      const opensFence = FENCE.test(line) && stepFence(null, line) !== null;
      const mathOpen = opensMath(line);
      const listJoin = kind === "list" && cur.length > 0 && indented;

      let join: boolean;
      if (cur.length === 0) join = true;
      else if (ended) join = kind === "list" && (indented || MARKER.test(line));
      else if (opensFence || mathOpen) join = listJoin;
      else {
        switch (kind) {
          case "heading":
            join = false;
            break;
          case "para":
            join = SETEXT.test(line) || !(HEADING.test(line) || RULE.test(line) || MARKER.test(line) || QUOTE.test(line));
            break;
          case "list":
            join = indented || !(HEADING.test(line) || RULE.test(line)) || MARKER.test(line);
            break;
          case "table":
            join = line.includes("|");
            break;
          case "quote":
            join = !(HEADING.test(line) || RULE.test(line));
            break;
          default:
            join = false;
        }
      }

      if (!join) {
        flush();
      }
      if (cur.length === 0 || !join) {
        kind = opensFence || mathOpen ? "other" : classify(i);
        if (kind === "heading" && !HEADING.test(line) && !RULE.test(line)) kind = "para";
      } else if (ended) {
        ended = false;
      }

      cur.push(raw);
      if (opensFence) fence = stepFence(null, line);
      else if (mathOpen) math = true;
    }
    flush();
    return blocks.length ? blocks : [text];
  } catch {
    return [text];
  }
}

/** Link reference definitions found anywhere in text outside fences, joined by newline ("" when none). */
export function referenceDefs(text: string): string {
  const out: string[] = [];
  let fence: Fence | null = null;
  for (const raw of text.split("\n")) {
    const line = raw.replace(/\r$/, "");
    if (fence || FENCE.test(line)) {
      fence = stepFence(fence, line);
      continue;
    }
    if (REF_DEF.test(line)) out.push(line);
  }
  return out.join("\n");
}

/** True when the block contains a reference-style link or image use. */
export function usesReferences(block: string): boolean {
  return REF_USE.test(block);
}
