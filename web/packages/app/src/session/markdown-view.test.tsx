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
  it("mounts MermaidBlock for mermaid fences only when not streaming", async () => {
    mocks.render.mockResolvedValue({ svg: '<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>' });
    const [streaming, setStreaming] = createSignal(true);
    const { container } = render(() => <MarkdownView text={"```mermaid\ngraph TD; A-->B\n```"} streaming={streaming()} />);
    await Promise.resolve();
    expect(container.querySelector("[data-mermaid-block]")).toBeNull();
    setStreaming(false);
    await waitFor(() => expect(container.querySelector("[data-mermaid-block]")).not.toBeNull());
    await waitFor(() => expect(container.querySelector("[data-mermaid-svg] svg")).not.toBeNull());
  });
});
