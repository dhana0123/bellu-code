import type { CommandInfo } from "@bellucode/client";

export type ParsedSlash = { name: string; query: string; args: string };

/**
 * Parses a leading slash command. Returns null unless the text starts with "/"
 * and the caret is after it. The word after the slash is the name (and the
 * query); everything after the first whitespace is the arguments.
 */
export function parseSlash(text: string, caret: number): ParsedSlash | null {
  if (!text.startsWith("/") || caret < 1) return null;
  const rest = text.slice(1);
  const m = /\s/.exec(rest);
  if (!m) return { name: rest, query: rest, args: "" };
  const name = rest.slice(0, m.index);
  return { name, query: name, args: rest.slice(m.index + 1) };
}

/** Keeps entries whose name starts with the query (case-insensitive), preserving order. */
export function filterCommands<T extends Pick<CommandInfo, "name">>(list: readonly T[], query: string): T[] {
  const q = query.toLowerCase();
  return list.filter((c) => c.name.toLowerCase().startsWith(q));
}
