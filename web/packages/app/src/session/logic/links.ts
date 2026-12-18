import type { Message, Part } from "@bellucode/client";

const PATH_TOOLS = new Set(["read", "write", "edit"]);
const LINK_CLASS = "cursor-pointer text-primary underline underline-offset-2";
const SESSION_ID = /(?<![\w-])ses_[A-Za-z0-9]+(?![\w-])/g;
const LINE_SUFFIX = /^(.*?):(\d+)(?::(\d+))?$/;

const norm = (p: string) => p.replace(/^\.\//, "");

/** Paths the session touched: `changed_files` of its messages plus `path` inputs of read/write/edit tool parts. */
export function fileLinkTargets(messages: Message[], parts: Record<string, Part[]>): Set<string> {
  const out = new Set<string>();
  const add = (p: unknown) => {
    if (typeof p === "string" && p.trim() !== "") out.add(norm(p.trim()));
  };
  for (const m of messages) {
    for (const f of m.changed_files ?? []) add(f);
    for (const part of parts[m.id] ?? []) {
      if (part.type !== "tool") continue;
      const d = part.data as { tool?: unknown; input?: unknown } | null | undefined;
      if (!d || typeof d.tool !== "string" || !PATH_TOOLS.has(d.tool)) continue;
      if (d.input && typeof d.input === "object") add((d.input as Record<string, unknown>).path);
    }
  }
  return out;
}

/** Splits `path[:line[:col]]` into its parts. */
export function parseFileTarget(target: string): { path: string; line?: number } {
  const m = LINE_SUFFIX.exec(target);
  if (!m || !m[1]) return { path: norm(target) };
  return { path: norm(m[1]), line: Number(m[2]) };
}

function fileSpan(doc: Document, path: string, line: number | undefined): HTMLSpanElement {
  const span = doc.createElement("span");
  span.setAttribute("data-file-path", path);
  if (line !== undefined) span.setAttribute("data-line", String(line));
  span.setAttribute("role", "link");
  span.setAttribute("tabindex", "0");
  span.className = LINK_CLASS;
  return span;
}

function sessionSpan(doc: Document, id: string): HTMLSpanElement {
  const span = doc.createElement("span");
  span.setAttribute("data-session-id", id);
  span.setAttribute("role", "link");
  span.setAttribute("tabindex", "0");
  span.className = LINK_CLASS;
  return span;
}

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

function pathRegex(known: Set<string>): RegExp | undefined {
  const paths = [...known].filter(Boolean).sort((a, b) => b.length - a.length);
  if (paths.length === 0) return undefined;
  // Boundaries keep `a/b.ts` from matching inside `xa/b.ts` or `a/b.tsx`; optional `:line[:col]` follows.
  return new RegExp(`(?<![\\w./-])(?:\\./)?(${paths.map(escapeRe).join("|")})(?::(\\d+)(?::\\d+)?)?(?![\\w-])`, "g");
}

type Hit = { start: number; end: number; node: HTMLSpanElement };

function scan(doc: Document, text: string, re: RegExp | undefined, sessions: boolean): Hit[] {
  const hits: Hit[] = [];
  if (re) {
    for (const m of text.matchAll(re)) {
      const s = m.index ?? 0;
      const span = fileSpan(doc, m[1] ?? "", m[2] ? Number(m[2]) : undefined);
      hits.push({ start: s, end: s + m[0].length, node: span });
    }
  }
  if (sessions) {
    for (const m of text.matchAll(SESSION_ID)) {
      const s = m.index ?? 0;
      const e = s + m[0].length;
      if (hits.some((h) => s < h.end && e > h.start)) continue;
      hits.push({ start: s, end: e, node: sessionSpan(doc, m[0]) });
    }
  }
  return hits.sort((a, b) => a.start - b.start);
}

/**
 * Annotates a rendered markdown tree in place. Schemeless markdown link targets (`[x](src/a.ts:3)`,
 * emitted by `renderMarkdown` as `[data-file-link]`), known file paths and `ses_...` ids become
 * `role="link"` spans carrying `data-file-path` / `data-line` / `data-session-id`. Text inside fenced
 * blocks (`pre`) is never touched; inline `code` only matches known files. All text goes through text nodes.
 */
export function annotateLinks(root: Element, knownFiles: Set<string>): void {
  const doc = root.ownerDocument;
  for (const el of Array.from(root.querySelectorAll("[data-file-link]"))) {
    const target = el.getAttribute("data-file-link") ?? "";
    el.removeAttribute("data-file-link");
    if (el.closest("pre")) continue;
    const { path, line } = parseFileTarget(target);
    el.setAttribute("data-file-path", path);
    if (line !== undefined) el.setAttribute("data-line", String(line));
    el.setAttribute("role", "link");
    el.setAttribute("tabindex", "0");
    el.className = LINK_CLASS;
  }
  const re = pathRegex(knownFiles);
  const walker = doc.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  for (let n = walker.nextNode(); n; n = walker.nextNode()) nodes.push(n as Text);
  for (const node of nodes) {
    const parent = node.parentElement;
    if (!parent || parent.closest("pre, a, svg, [data-code-block], [data-mermaid-block], [data-file-path], [data-session-id]")) continue;
    const text = node.data;
    const hits = scan(doc, text, re, true);
    if (hits.length === 0) continue;
    const frag = doc.createDocumentFragment();
    let at = 0;
    for (const h of hits) {
      if (h.start > at) frag.append(doc.createTextNode(text.slice(at, h.start)));
      h.node.append(doc.createTextNode(text.slice(h.start, h.end)));
      frag.append(h.node);
      at = h.end;
    }
    if (at < text.length) frag.append(doc.createTextNode(text.slice(at)));
    node.replaceWith(frag);
  }
}
