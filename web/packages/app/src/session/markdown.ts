import katex from "katex";
import { Marked, type Tokens } from "marked";

const escapeHtml = (s: string) =>
  s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function math(src: string, displayMode: boolean): string {
  // throwOnError false: invalid LaTeX is shown as red source text, not an exception.
  return katex.renderToString(src, { displayMode, throwOnError: false, trust: false, output: "htmlAndMathml" });
}

interface MathToken extends Tokens.Generic {
  type: "blockMath" | "inlineMath";
  text: string;
}

// A markdown link target with no URL scheme and no anchor/protocol-relative form is a file reference
// (optionally `:line` or `:line:col`); `a.ts:12` is a path, not a scheme.
const SCHEME = /^[a-z][a-z0-9+.-]*:(?!\d+(?::\d+)?$)/i;
const isFileTarget = (href: string) => href !== "" && !href.startsWith("#") && !href.startsWith("//") && !SCHEME.test(href);
/** UTF-8 safe base64 (btoa alone rejects code points above U+00FF). */
export function toBase64(s: string): string {
  let bin = "";
  for (const b of new TextEncoder().encode(s)) bin += String.fromCharCode(b);
  return btoa(bin);
}
export function fromBase64(b64: string): string {
  const bin = atob(b64);
  return new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0)));
}
const SAFE_HREF = /^(https?:|mailto:|#|\/)/i;

const marked = new Marked({
  gfm: true,
  breaks: false,
  extensions: [
    {
      name: "blockMath",
      level: "block",
      start: (src: string) => src.indexOf("$$"),
      tokenizer(src: string) {
        const m = /^\$\$\n?([\s\S]+?)\n?\$\$(?:\n|$)/.exec(src);
        return m ? ({ type: "blockMath", raw: m[0], text: m[1] ?? "" } satisfies MathToken) : undefined;
      },
      renderer: (t) => `<div class="math-block">${math((t as MathToken).text, true)}</div>\n`,
    },
    {
      name: "inlineMath",
      level: "inline",
      start: (src: string) => src.indexOf("$"),
      tokenizer(src: string) {
        // $$..$$ inline, \(..\), or $..$ whose content does not start or end with a space (so prices stay text).
        const m = /^\$\$([^\n]+?)\$\$/.exec(src) ?? /^\\\((.+?)\\\)/.exec(src) ?? /^\$(?!\s)((?:\\\$|[^$\n])+?)(?<!\s)\$(?!\d)/.exec(src);
        return m ? ({ type: "inlineMath", raw: m[0], text: m[1] ?? "" } satisfies MathToken) : undefined;
      },
      renderer: (t) => math((t as MathToken).text, false),
    },
  ],
  renderer: {
    // Raw HTML in model output is shown as text, never injected.
    html: (token) => escapeHtml(token.text),
    link(token) {
      const text = this.parser.parseInline(token.tokens);
      if (isFileTarget(token.href)) return `<span data-file-link="${escapeHtml(token.href)}">${text}</span>`;
      if (!SAFE_HREF.test(token.href)) return text;
      return `<a href="${escapeHtml(token.href)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
    },
    // A placeholder that MarkdownView upgrades to CodeBlock / MermaidBlock; the inner pre is the no-JS/streaming fallback.
    code(token) {
      const lang = (token.lang ?? "").trim().split(/\s+/)[0] ?? "";
      const mermaid = lang.toLowerCase() === "mermaid" ? ` data-mermaid-b64="${toBase64(token.text)}"` : "";
      const code = `<pre><code>${escapeHtml(token.text)}</code></pre>`;
      return `<div data-code-block data-lang="${escapeHtml(lang)}" data-code-b64="${toBase64(token.text)}"${mermaid}>${code}</div>\n`;
    },
    image: (token) => escapeHtml(token.text || token.href),
  },
});

/** Renders markdown (with LaTeX in `$..$`, `$$..$$` and `\(..\)`) to safe HTML. */
export function renderMarkdown(source: string): string {
  return marked.parse(source, { async: false });
}
