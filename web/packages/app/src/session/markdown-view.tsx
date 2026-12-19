import { createEffect, createMemo, onCleanup } from "solid-js";
import { render } from "solid-js/web";
import "katex/dist/katex.min.css";
import { cn } from "@bellucode/ui";
import { annotateLinks } from "./logic/links";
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

/**
 * Renders markdown text with themed typography. Output is sanitised by `renderMarkdown`, then file and
 * session references are annotated in place (`targets` is the set from `fileLinkTargets`). Fenced code and
 * mermaid placeholders are upgraded to CodeBlock / MermaidBlock; while `streaming`, a trailing unclosed fence
 * and all mermaid fences stay plain.
 */
export function MarkdownView(props: { text: string; class?: string; targets?: Set<string>; streaming?: boolean }) {
  const html = createMemo(() => renderMarkdown(props.text));
  let el: HTMLDivElement | undefined;
  const mounted = new Map<Element, () => void>();
  const disposeAll = () => {
    for (const dispose of mounted.values()) dispose();
    mounted.clear();
  };
  // Runs after innerHTML is applied for the current html (effects run after render effects).
  createEffect(() => {
    html();
    const known = props.targets;
    const streaming = props.streaming === true;
    const openTail = streaming && hasOpenFence(props.text);
    if (!el) return;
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
      if (mermaid !== undefined && streaming) return;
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
  return <div ref={el} data-markdown class={cn(STYLE, props.class)} innerHTML={html()} />;
}
