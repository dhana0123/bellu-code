import { cleanup, render, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
const mocks = vi.hoisted(() => ({ render: vi.fn(), initialize: vi.fn() }));
vi.mock("mermaid", () => ({ default: { render: mocks.render, initialize: mocks.initialize } }));
import { fromBase64, renderMarkdown, toBase64 } from "./markdown";
import { hasOpenFence, MarkdownView } from "./markdown-view";
afterEach(cleanup);
const placeholders = (c: HTMLElement) => c.querySelectorAll("[data-markdown] [data-code-b64]");
const enhanced = (c: HTMLElement) => c.querySelectorAll("[data-code-b64] [data-code-lang]");
describe("code placeholders", () => {
  it("round-trips UTF-8 through base64 and escapes the fallback", () => {
    expect(fromBase64(toBase64("héllo ✓ 日本"))).toBe("héllo ✓ 日本");
    const html = renderMarkdown("```ts\n<b>✓</b>\n```");
    expect(html).toContain('data-lang="ts"');
    expect(html).toContain("<pre><code>&lt;b&gt;✓&lt;/b&gt;</code></pre>");
  });
  it("detects an unclosed trailing fence", () => {
    expect(hasOpenFence("a\n```ts\nx")).toBe(true);
    expect(hasOpenFence("```ts\nx\n```\n")).toBe(false);
    expect(hasOpenFence("~~~\nx")).toBe(true);
  });
});
describe("MarkdownView code enhancement", () => {
  it("enhances a closed fence", async () => {
    const { container } = render(() => <MarkdownView text={"```ts\nconst a = 1\n```"} />);
    await waitFor(() => expect(enhanced(container).length).toBe(1));
    expect(container.querySelector("[data-code-lang]")!.textContent).toBe("ts");
  });
  it("keeps the open trailing fence plain while streaming, enhancing closed ones", async () => {
    const text = "```ts\nclosed\n```\n\n```ts\nopen = 1";
    const { container } = render(() => <MarkdownView text={text} streaming />);
    await waitFor(() => expect(enhanced(container).length).toBe(1));
    expect(placeholders(container).length).toBe(2);
    expect(placeholders(container)[1]!.querySelector("pre")!.textContent).toContain("open = 1");
    expect(placeholders(container)[1]!.querySelector("[data-code-lang]")).toBeNull();
  });
  it("does not remount on re-render with unchanged text", async () => {
    const [streaming, setStreaming] = createSignal(true);
    const [other, setOther] = createSignal(0);
    const { container } = render(() => <MarkdownView text={"```ts\nx\n```"} streaming={streaming()} targets={new Set([String(other())])} />);
    await waitFor(() => expect(enhanced(container).length).toBe(1));
    const first = container.querySelector("[data-code-lang]");
    setStreaming(false);
    setOther(1);
    await Promise.resolve();
    expect(enhanced(container).length).toBe(1);
    expect(container.querySelector("[data-code-lang]")).toBe(first);
  });
  it("mounts MermaidBlock once its fence closes, while still streaming", async () => {
    mocks.render.mockResolvedValue({ svg: '<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>' });
    const [text, setText] = createSignal("```mermaid\ngraph TD; A-->B");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    await Promise.resolve();
    expect(container.querySelector("[data-mermaid-block]")).toBeNull();
    setText("```mermaid\ngraph TD; A-->B\n```");
    await waitFor(() => expect(container.querySelector("[data-mermaid-block]")).not.toBeNull());
    await waitFor(() => expect(container.querySelector("[data-mermaid-svg] svg")).not.toBeNull());
  });
});
const blockEls = (c: HTMLElement) => Array.from(c.querySelectorAll<HTMLElement>("[data-md-block]"));
describe("MarkdownView block rendering", () => {
  it("renders a data-markdown root with one element per block", () => {
    const { container } = render(() => <MarkdownView text={"# T\n\npara one\n\n- a\n- b"} />);
    expect(container.querySelector("[data-markdown]")).not.toBeNull();
    expect(blockEls(container).length).toBe(3);
  });
  it("keeps earlier block nodes across a delta and re-renders only the last block", () => {
    const [text, setText] = createSignal("first para\n\nsecond");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    const before = blockEls(container);
    const firstChild = before[0]!.firstElementChild;
    const lastChild = before[1]!.firstElementChild;
    setText("first para\n\nsecond grows");
    const after = blockEls(container);
    expect(after[0]).toBe(before[0]);
    expect(after[0]!.firstElementChild).toBe(firstChild);
    expect(after[1]!.firstElementChild).not.toBe(lastChild);
    expect(after[1]!.textContent).toContain("second grows");
  });
  it("removes surplus block elements when the block count shrinks", () => {
    const [text, setText] = createSignal("a\n\nb\n\nc");
    const { container } = render(() => <MarkdownView text={text()} />);
    expect(blockEls(container).length).toBe(3);
    setText("a");
    expect(blockEls(container).length).toBe(1);
    expect(container.textContent).not.toContain("c");
  });
  it("renders an open streaming mermaid fence as plain code", async () => {
    const { container } = render(() => <MarkdownView text={"```mermaid\ngraph TD; A-->B"} streaming />);
    await Promise.resolve();
    expect(container.querySelector("[data-mermaid-block]")).toBeNull();
    expect(container.querySelector("pre")!.textContent).toContain("graph TD");
  });
});
describe("MarkdownView safety", () => {
  it("escapes raw HTML in every block", () => {
    const { container } = render(() => <MarkdownView text={"<script>alert(1)</script>\n\nsecond <img src=x onerror=y>"} />);
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
    expect(container.textContent).toContain("<script>");
    expect(container.textContent).toContain("<img");
  });
  it("drops unsafe link URLs but keeps safe ones", () => {
    const { container } = render(() => <MarkdownView text={"[bad](javascript:alert(1))\n\n[ok](https://example.com/x)"} />);
    const anchors = Array.from(container.querySelectorAll("a"));
    expect(anchors.map((a) => a.getAttribute("href"))).toEqual(["https://example.com/x"]);
    expect(container.textContent).toContain("bad");
  });
});
describe("MarkdownView reference definitions", () => {
  it("resolves a reference against a definition in a later block", () => {
    const { container } = render(() => <MarkdownView text={"see [docs][d]\n\nmiddle\n\n[d]: https://example.com/docs"} />);
    expect(container.querySelector("a")?.getAttribute("href")).toBe("https://example.com/docs");
  });
  it("re-renders only blocks that use references when definitions change", () => {
    const [text, setText] = createSignal("plain one\n\nuses [x][r]\n\n[r]: https://a.example/");
    const { container } = render(() => <MarkdownView text={text()} />);
    const before = blockEls(container);
    const plain = before[0]!.firstElementChild;
    const uses = before[1]!.firstElementChild;
    setText("plain one\n\nuses [x][r]\n\n[r]: https://b.example/");
    const after = blockEls(container);
    expect(after[0]!.firstElementChild).toBe(plain);
    expect(after[1]!.firstElementChild).not.toBe(uses);
    expect(after[1]!.querySelector("a")?.getAttribute("href")).toBe("https://b.example/");
  });
});
describe("MarkdownView streaming tail healing", () => {
  it("renders a half-written bold tail as strong while streaming", () => {
    const { container } = render(() => <MarkdownView text={"intro\n\nsome **bold te"} streaming />);
    const strong = container.querySelector("strong");
    expect(strong?.textContent).toBe("bold te");
    expect(container.textContent).not.toContain("**");
  });
  it("leaves a settled block unchanged", () => {
    const { container } = render(() => <MarkdownView text={"half **open\n\nnext"} streaming />);
    const blocks = blockEls(container);
    expect(blocks[0]!.querySelector("strong")).toBeNull();
    expect(blocks[0]!.textContent).toContain("**open");
  });
  it("shows raw text when not streaming", () => {
    const { container } = render(() => <MarkdownView text={"some **bold te"} />);
    expect(container.querySelector("strong")).toBeNull();
    expect(container.textContent).toContain("**bold te");
  });
  it("renders the original text once the stream finishes", () => {
    const [streaming, setStreaming] = createSignal(true);
    const { container } = render(() => <MarkdownView text={"some **bold te"} streaming={streaming()} />);
    expect(container.querySelector("strong")).not.toBeNull();
    setStreaming(false);
    expect(container.querySelector("strong")).toBeNull();
    expect(container.textContent).toContain("some **bold te");
  });
  it("holds a bare list marker as an empty tail without touching earlier blocks", () => {
    const [text, setText] = createSignal("first\n\n-");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    const before = blockEls(container);
    expect(before[1]!.textContent).toBe("");
    const firstChild = before[0]!.firstElementChild;
    setText("first\n\n- item");
    expect(blockEls(container)[0]!.firstElementChild).toBe(firstChild);
    expect(blockEls(container)[1]!.textContent).toContain("item");
  });
});
