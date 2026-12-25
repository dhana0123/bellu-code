import { createEffect, createMemo, createRenderEffect, Index, onCleanup, untrack } from "solid-js";
import { render } from "solid-js/web";
import "katex/dist/katex.min.css";
import { cn } from "@bellucode/ui";
import { annotateLinks } from "./logic/links";
import { healBlock } from "./logic/md-heal";
import { createBlockStream } from "./logic/md-block-stream";
import { referenceDefs, usesReferences } from "./logic/md-blocks";
import { fromBase64, renderMarkdown } from "./markdown";
import { CodeBlock } from "./markdown/code-block";
import { MermaidBlock } from "./markdown/mermaid-block";
/** Typography of rendered markdown; also used by the skill editor so editing looks like reading. */
export const MARKDOWN_STYLE = [
  "text-sm leading-relaxed break-words",
  "[&_h1]:mt-4 [&_h1]:mb-2 [&_h1]:text-xl [&_h1]:font-semibold",
  "[&_h2]:mt-4 [&_h2]:mb-2 [&_h2]:text-lg [&_h2]:font-semibold",
  "[&_h3]:mt-3 [&_h3]:mb-1 [&_h3]:text-base [&_h3]:font-semibold",
  "[&_p]:my-2",
  "[&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-6 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-6 [&_li]:my-0.5",
  "[&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[0.85em]",
  "[&_pre]:my-3 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:border [&_pre]:border-border [&_pre]:bg-muted [&_pre]:p-3",
  "[&_pre_code]:bg-transparent [&_pre_code]:p-0",
  "[&_table]:my-3 [&_table]:w-full [&_table]:border-collapse [&_th]:border [&_th]:border-border [&_th]:px-2 [&_th]:py-1 [&_th]:text-left [&_td]:border [&_td]:border-border [&_td]:px-2 [&_td]:py-1",
  "[&_a]:text-primary [&_a]:underline [&_a]:underline-offset-2",
  "[&_blockquote]:my-2 [&_blockquote]:border-l-2 [&_blockquote]:border-border [&_blockquote]:pl-3 [&_blockquote]:text-muted-foreground",
  "[&_.math-block]:my-3 [&_.math-block]:overflow-x-auto",
].join(" ");
const STYLE = MARKDOWN_STYLE;

/** True when the text ends inside a fenced block that has not been closed yet (a streaming tail). */
export function hasOpenFence(text: string): boolean {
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

function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

/** Upper bound on cached settled-block HTML strings per view. */
const HTML_CACHE_MAX = 500;

function sameBlocks(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((x, i) => x === b[i]);
}

/**
 * Renders markdown text with themed typography. The text is split into top-level blocks and each block renders
 * into its own element, so a streamed delta only re-renders the blocks whose source changed. Output is sanitised
 * by `renderMarkdown`, then file and session references are annotated in place (`targets` is the set from
 * `fileLinkTargets`). Fenced code and mermaid placeholders are upgraded to CodeBlock / MermaidBlock once; while
 * `streaming`, a trailing unclosed fence stays plain and a fence mounts as soon as it closes.
 */
export function MarkdownView(props: { text: string; class?: string; targets?: Set<string>; streaming?: boolean }) {
  const stream = createBlockStream();
  const htmlCache = new Map<string, string>();
  let prevText = "";
  const blocks = createMemo(
    () => {
      const text = props.text;
      // A replacement (not an append) restarts the stream, so cached HTML of the old text is dropped.
      if (!text.startsWith(prevText)) {
        stream.reset();
        htmlCache.clear();
      }
      prevText = text;
      return stream.update(text).slice();
    },
    [] as string[],
    { equals: sameBlocks },
  );
  const settled = createMemo(() => {
    blocks();
    return stream.settled();
  });
  const cache = {
    get: (key: string) => htmlCache.get(key),
    set: (key: string, html: string) => {
      if (htmlCache.size >= HTML_CACHE_MAX) htmlCache.delete(htmlCache.keys().next().value as string);
      htmlCache.set(key, html);
    },
  };
  const defs = createMemo(() => referenceDefs(props.text));
  return (
    <div data-markdown class={cn(STYLE, props.class)}>
      <Index each={blocks()}>
        {(src, i) => (
          <MarkdownBlock
            source={src()}
            defs={defs()}
            settled={i < settled()}
            cache={cache}
            targets={props.targets}
            streaming={props.streaming === true}
            last={i === blocks().length - 1}
          />
        )}
      </Index>
    </div>
  );
}

interface HtmlCache {
  get(key: string): string | undefined;
  set(key: string, html: string): void;
}

function MarkdownBlock(props: { source: string; defs: string; settled: boolean; cache: HtmlCache; targets?: Set<string>; streaming: boolean; last: boolean }) {
  const el = (<div data-md-block />) as HTMLDivElement;
  const mounted = new Map<Element, () => void>();
  const disposeAll = () => {
    for (const dispose of mounted.values()) dispose();
    mounted.clear();
  };
  // Used definitions are part of the key so a late definition re-renders only blocks that reference one.
  // Only the streaming tail is healed. The key uses the healed text, so toggling streaming re-renders
  // the block exactly when healing changes its output.
  const healed = () => props.streaming && props.last;
  // Trailing blank lines never change the output; trimming keeps a block's key stable when the next block starts.
  const shown = createMemo(() => {
    const source = props.source.trimEnd();
    return healed() ? healBlock(source) : source;
  });
  const renderKey = createMemo(() => shown() + "\0" + (props.defs && usesReferences(props.source) ? props.defs : ""));

  createRenderEffect(() => {
    renderKey();
    // Inputs are read untracked: only renderKey decides when this block re-renders.
    untrack(() => {
      const src = props.source;
      const isHealed = healed();
      const text = shown();
      const withDefs = props.defs && usesReferences(src) ? text + "\n\n" + props.defs : text;
      try {
        const key = props.settled && !isHealed ? withDefs : undefined;
        let html = key === undefined ? undefined : props.cache.get(key);
        if (html === undefined) {
          html = renderMarkdown(withDefs);
          if (key !== undefined) props.cache.set(key, html);
        }
        el.innerHTML = html;
      } catch {
        el.innerHTML = "<pre>" + escapeHtml(src) + "</pre>";
      }
    });
  });

  // Runs after the render effect above wrote this block's HTML.
  createEffect(() => {
    renderKey();
    const known = props.targets;
    const openTail = props.streaming && props.last && hasOpenFence(props.source);
    annotateLinks(el, known ?? new Set());
    for (const [host, dispose] of mounted) {
      if (!el.contains(host)) {
        dispose();
        mounted.delete(host);
      }
    }
    const hosts = Array.from(el.querySelectorAll<HTMLElement>("[data-code-block][data-code-b64]"));
    hosts.forEach((host, i) => {
      if (mounted.has(host)) return;
      if (openTail && i === hosts.length - 1) return;
      const mermaid = host.dataset.mermaidB64;
      const code = fromBase64(host.dataset.codeB64 ?? "");
      const lang = host.dataset.lang || undefined;
      host.textContent = "";
      mounted.set(
        host,
        render(() => (mermaid !== undefined ? <MermaidBlock source={fromBase64(mermaid)} /> : <CodeBlock code={code} lang={lang} />), host),
      );
    });
  });
  onCleanup(disposeAll);
  return el;
}
