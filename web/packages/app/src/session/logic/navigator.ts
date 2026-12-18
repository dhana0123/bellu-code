import type { Message, Part } from "@bellucode/client";

export interface NavMark {
  messageId: string;
  prompt: string;
  changedFiles: string[];
}

/** Characters of the prompt kept on a mark (the card shows the first 200, Req 14.2). */
const PROMPT_MAX = 200;

function promptOf(parts: readonly Part[] | undefined): string {
  let out = "";
  for (const p of parts ?? []) {
    if (p.type !== "text") continue;
    const d = p.data as { text?: unknown } | null | undefined;
    if (typeof d?.text === "string") out += (out ? "\n" : "") + d.text;
  }
  return out.slice(0, PROMPT_MAX);
}

/**
 * One mark per non-synthetic user message, in message order (Req 14.1).
 * Messages in `hidden` (ids a staged revert hides) get no mark (Req 14.10); the server already omits them by default.
 * `changedFiles` comes from the user message itself, falling back to the assistant messages of its turn up to the next user message.
 */
export function marksFor(messages: readonly Message[], parts: Record<string, Part[]>, hidden?: ReadonlySet<string>): NavMark[] {
  const marks: NavMark[] = [];
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i]!;
    if (m.role !== "user" || m.synthetic || hidden?.has(m.id)) continue;
    const files = new Set<string>(m.changed_files ?? []);
    for (let j = i + 1; j < messages.length && messages[j]!.role !== "user"; j++) {
      for (const f of messages[j]!.changed_files ?? []) files.add(f);
    }
    marks.push({ messageId: m.id, prompt: promptOf(parts[m.id]), changedFiles: [...files] });
  }
  return marks;
}

/**
 * At most `max` marks, evenly spread, always keeping the first, the last and `current` when present (Req 14.11).
 * Order is preserved.
 */
export function sampleMarks(marks: readonly NavMark[], current: string | null, max: number): NavMark[] {
  const n = marks.length;
  if (n === 0 || max <= 0) return [];
  if (n <= max) return [...marks];
  const keep = new Set<number>([0, n - 1]);
  const cur = current === null ? -1 : marks.findIndex((m) => m.messageId === current);
  if (cur >= 0) keep.add(cur);
  // Spread the remaining budget over the interior, then top up from the left if rounding collided.
  const slots = Math.max(max, keep.size);
  const free = slots - keep.size;
  for (let k = 1; k <= free; k++) keep.add(Math.round((k * (n - 1)) / (free + 1)));
  for (let i = 0; keep.size < slots && i < n; i++) keep.add(i);
  return [...keep].sort((a, b) => a - b).map((i) => marks[i]!);
}

/** The id to highlight: `topVisibleMessageId` when it is one of the marks, else null. Callers observe user-message markers, so the top-visible id is a user message id. */
export function activeMark(marks: readonly NavMark[], topVisibleMessageId: string | null): string | null {
  if (marks.length === 0 || topVisibleMessageId === null) return null;
  const at = marks.findIndex((m) => m.messageId === topVisibleMessageId);
  return at >= 0 ? marks[at]!.messageId : null;
}
