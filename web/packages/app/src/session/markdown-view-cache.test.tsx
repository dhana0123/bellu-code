import { cleanup, render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
vi.mock("mermaid", () => ({ default: { render: vi.fn(), initialize: vi.fn() } }));
const spy = vi.hoisted(() => ({ calls: [] as string[] }));
vi.mock("./markdown", async (orig) => {
  const mod = await orig<typeof import("./markdown")>();
  return {
    ...mod,
    renderMarkdown: (s: string) => {
      spy.calls.push(s);
      return mod.renderMarkdown(s);
    },
  };
});
import { MarkdownView } from "./markdown-view";
afterEach(() => {
  cleanup();
  spy.calls.length = 0;
});
const blocksOf = (c: HTMLElement) => Array.from(c.querySelectorAll("[data-md-block]"));
const base = "# one\n\npara two\n\npara three\n\n";
describe("MarkdownView settled block cache", () => {
  it("keeps settled DOM nodes and does not re-render them after an append", () => {
    const [text, setText] = createSignal(base + "tail a");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    const before = blocksOf(container);
    const settledNode = before[0]!;
    const calls = spy.calls.length;
    setText(base + "tail a more\n\nnext");
    const after = blocksOf(container);
    expect(after[0]).toBe(settledNode);
    expect(spy.calls.slice(calls).some((c) => c.startsWith("# one"))).toBe(false);
    expect(after.length).toBeGreaterThan(before.length);
  });
  it("re-renders after a text replacement", () => {
    const [text, setText] = createSignal(base + "tail");
    const { container } = render(() => <MarkdownView text={text()} />);
    setText("# other\n\nx\n\ny\n\nz");
    expect(container.querySelector("h1")!.textContent).toBe("other");
    expect(spy.calls.some((c) => c.startsWith("# other"))).toBe(true);
  });
});
