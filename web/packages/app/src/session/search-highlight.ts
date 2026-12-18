import type { SearchMatch } from "./logic/search";

const ALL = "bellu-search";
const CURRENT = "bellu-search-current";

interface HighlightRegistry {
  set(name: string, value: unknown): unknown;
  delete(name: string): unknown;
}
type HighlightCtor = new (...ranges: Range[]) => unknown;

function support(): { registry: HighlightRegistry; Highlight: HighlightCtor } | undefined {
  if (typeof CSS === "undefined" || !("highlights" in CSS)) return undefined;
  const Highlight = (globalThis as { Highlight?: HighlightCtor }).Highlight;
  if (!Highlight) return undefined;
  return { registry: (CSS as unknown as { highlights: HighlightRegistry }).highlights, Highlight };
}

/** Ranges for every case-insensitive occurrence of `needle` in the article's concatenated text nodes (may span nodes). */
function rangesIn(article: Element, needle: string): Range[] {
  const nodes: { node: Text; start: number }[] = [];
  let text = "";
  const walker = document.createTreeWalker(article, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    nodes.push({ node: n as Text, start: text.length });
    text += n.nodeValue ?? "";
  }
  const hay = text.toLowerCase();
  const out: Range[] = [];
  const locate = (offset: number, end: boolean) => {
    for (let i = nodes.length - 1; i >= 0; i--) {
      const { node, start } = nodes[i]!;
      if (offset > start || (offset === start && !end)) return { node, at: offset - start };
    }
    return undefined;
  };
  for (let from = 0; ; ) {
    const at = hay.indexOf(needle, from);
    if (at < 0) break;
    from = at + needle.length;
    const a = locate(at, false);
    const b = locate(at + needle.length, true);
    if (!a || !b) continue;
    const r = document.createRange();
    r.setStart(a.node, a.at);
    r.setEnd(b.node, b.at);
    out.push(r);
  }
  return out;
}

/**
 * In-conversation match highlighting with the CSS Custom Highlight API.
 * Called whenever the matches or the current match change; `current` is -1 (and `matches` empty) to clear.
 *
 * `SearchMatch` offsets index the part's raw markdown, which differs from the rendered DOM text, so they are
 * not used for positioning. Instead each matched message's article is scanned for `query` (case-insensitive)
 * over its text nodes in document order. The k-th match of a message in `matches` maps to the k-th rendered
 * occurrence in that article, so the current match is highlighted correctly as long as rendering does not hide
 * or add occurrences. When the API is unavailable this is a silent no-op; navigation and counts are unaffected.
 */
export function highlightMatches(root: ParentNode | undefined, matches: readonly SearchMatch[], current: number, query = ""): void {
  const api = support();
  if (!api) return;
  api.registry.delete(ALL);
  api.registry.delete(CURRENT);
  const needle = query.toLowerCase();
  if (!root || needle === "" || matches.length === 0) return;
  const articles = new Map<string, Element>();
  for (const el of root.querySelectorAll("[data-timeline] [data-message-id]")) {
    articles.set(el.getAttribute("data-message-id") ?? "", el);
  }
  const all: Range[] = [];
  let currentRange: Range | undefined;
  let seen = new Map<string, number>();
  const cache = new Map<string, Range[]>();
  matches.forEach((m, i) => {
    const article = articles.get(m.messageId);
    if (!article) return;
    let ranges = cache.get(m.messageId);
    if (!ranges) {
      ranges = rangesIn(article, needle);
      cache.set(m.messageId, ranges);
      all.push(...ranges);
    }
    const k = seen.get(m.messageId) ?? 0;
    seen.set(m.messageId, k + 1);
    if (i === current) currentRange = ranges[k];
  });
  seen = new Map();
  if (all.length > 0) api.registry.set(ALL, new api.Highlight(...all));
  if (currentRange) api.registry.set(CURRENT, new api.Highlight(currentRange));
}
