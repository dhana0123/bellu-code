import type { FileRef } from "@bellucode/client";

export type MentionKind = "file" | "session" | "agent" | "resource";

export interface MentionTarget {
  kind: MentionKind;
  /** Text shown after the `@` */
  label: string;
  /** file: path, session: id, agent: name, resource: uri */
  value: string;
  /** MCP server label, for resources */
  server?: string;
}

export interface MentionGroup {
  title: string;
  items: MentionTarget[];
}

const isSpace = (c: string) => /\s/.test(c);

/** The mention being typed at `caret`, if any. */
export function activeMention(text: string, caret: number): { start: number; query: string } | null {
  if (caret < 0 || caret > text.length) return null;
  for (let i = caret - 1; i >= 0; i--) {
    const c = text[i];
    if (isSpace(c)) return null;
    if (c === "@") {
      if (i > 0 && !isSpace(text[i - 1])) return null;
      return { start: i, query: text.slice(i + 1, caret) };
    }
  }
  return null;
}

/** Replace text[start, caret) with `@<label> `; the caret lands after the space. */
export function insertMention(text: string, start: number, caret: number, target: MentionTarget): { text: string; caret: number } {
  const insert = `@${target.label} `;
  return { text: text.slice(0, start) + insert + text.slice(caret), caret: start + insert.length };
}

/** Find mentions of known targets (longest label wins). The text is never changed. */
export function resolveMentions(
  text: string,
  known: MentionTarget[],
): { files: FileRef[]; agents: string[]; sessions: MentionTarget[] } {
  const sorted = [...known].sort((a, b) => b.label.length - a.label.length);
  const files: FileRef[] = [];
  const agents: string[] = [];
  const sessions: MentionTarget[] = [];
  let i = 0;
  while (i < text.length) {
    if (text[i] !== "@" || (i > 0 && !isSpace(text[i - 1]))) {
      i++;
      continue;
    }
    const hit = sorted.find((t) => {
      if (!text.startsWith(t.label, i + 1)) return false;
      const end = i + 1 + t.label.length;
      return end === text.length || isSpace(text[end]);
    });
    if (!hit) {
      i++;
      continue;
    }
    if (hit.kind === "file") files.push({ kind: "path", name: hit.label, path: hit.value });
    else if (hit.kind === "resource") files.push({ kind: "mcp", name: hit.label, server: hit.server, uri: hit.value });
    else if (hit.kind === "agent") agents.push(hit.value);
    else sessions.push(hit);
    i += 1 + hit.label.length;
  }
  return { files, agents, sessions };
}

/** Group items by key, keeping first-appearance order of keys and item order within each. */
export function groupBy<T>(items: T[], key: (item: T) => string): { key: string; items: T[] }[] {
  const out = new Map<string, T[]>();
  for (const item of items) {
    const k = key(item);
    const list = out.get(k);
    if (list) list.push(item);
    else out.set(k, [item]);
  }
  return [...out].map(([k, v]) => ({ key: k, items: v }));
}

const TITLES: Record<Exclude<MentionKind, "resource">, string> = { file: "Files", session: "Sessions", agent: "Agents" };

/** Files, Sessions, Agents, then one group per MCP server for resources. Empty groups are omitted. */
export function groupTargets(targets: MentionTarget[]): MentionGroup[] {
  const groups: MentionGroup[] = [];
  for (const kind of ["file", "session", "agent"] as const) {
    const items = targets.filter((t) => t.kind === kind);
    if (items.length) groups.push({ title: TITLES[kind], items });
  }
  const resources = targets.filter((t) => t.kind === "resource");
  for (const g of groupBy(resources, (t) => t.server ?? "")) groups.push({ title: g.key || "Resources", items: g.items });
  return groups;
}

/** Move the active index one step with wraparound. */
export function moveActive(index: number, count: number, dir: "up" | "down"): number {
  if (count <= 0) return 0;
  return (index + (dir === "down" ? 1 : -1) + count) % count;
}
