import type { Message, Part } from "@bellucode/client";
import { describePart } from "../parts";

export interface SearchMatch {
  messageId: string;
  partId: string;
  start: number;
  end: number;
}

/** Case-insensitive, non-overlapping substring matches over text parts, in message order. */
export function findMatches(messages: Message[], parts: Record<string, Part[]>, query: string): SearchMatch[] {
  if (query === "") return [];
  const needle = query.toLowerCase();
  const out: SearchMatch[] = [];
  for (const m of messages) {
    for (const p of parts[m.id] ?? []) {
      if (p.type !== "text") continue;
      const view = describePart(p);
      if (view.kind !== "text") continue;
      const hay = view.text.toLowerCase();
      let from = 0;
      for (;;) {
        const at = hay.indexOf(needle, from);
        if (at < 0) break;
        out.push({ messageId: m.id, partId: p.id, start: at, end: at + needle.length });
        from = at + needle.length;
      }
    }
  }
  return out;
}
