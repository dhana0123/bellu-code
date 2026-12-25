import { cleanup, render } from "@solidjs/testing-library";
import { createSignal, onCleanup } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
const counts = vi.hoisted(() => ({ mounted: 0, disposed: 0, codes: [] as string[], mermaid: 0, mermaidDisposed: 0 }));
vi.mock("./markdown/code-block", () => ({
  CodeBlock: (props: { code: string }) => {
    counts.mounted++;
    counts.codes.push(props.code);
    onCleanup(() => counts.disposed++);
    return <div data-code-block data-mock-code>{props.code}</div>;
  },
}));
vi.mock("./markdown/mermaid-block", () => ({
  MermaidBlock: (props: { source: string }) => {
    counts.mermaid++;
    onCleanup(() => counts.mermaidDisposed++);
    return <div data-mermaid-block data-mock-mermaid>{props.source}</div>;
  },
}));
import { MarkdownView } from "./markdown-view";
afterEach(() => {
  cleanup();
  counts.mounted = 0;
  counts.disposed = 0;
  counts.codes = [];
  counts.mermaid = 0;
  counts.mermaidDisposed = 0;
});
describe("MarkdownView CodeBlock lifecycle", () => {
  it("mounts a completed code block once while later deltas grow other blocks", () => {
    const [text, setText] = createSignal("```ts\nconst a = 1\n```\n\ntail");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    expect(counts.mounted).toBe(1);
    const node = container.querySelector("[data-mock-code]");
    for (const t of ["tail grows", "tail grows more", "tail grows more still"]) setText("```ts\nconst a = 1\n```\n\n" + t);
    expect(counts.mounted).toBe(1);
    expect(counts.disposed).toBe(0);
    expect(container.querySelector("[data-mock-code]")).toBe(node);
  });
  it("remounts with the new source when the code block changes", () => {
    const [text, setText] = createSignal("```ts\none\n```");
    const { container } = render(() => <MarkdownView text={text()} />);
    expect(counts.mounted).toBe(1);
    setText("```ts\ntwo\n```");
    expect(counts.mounted).toBe(2);
    expect(counts.disposed).toBe(1);
    expect(counts.codes).toEqual(["one", "two"]);
    expect(container.querySelector("[data-mock-code]")!.textContent).toBe("two");
  });
  it("does not mount CodeBlock for the trailing open fence while streaming", () => {
    render(() => <MarkdownView text={"```ts\nopen"} streaming />);
    expect(counts.mounted).toBe(0);
  });
  it("keeps an open mermaid fence plain, then mounts MermaidBlock once on close without remounting as a paragraph grows", () => {
    const [text, setText] = createSignal("```mermaid\ngraph TD; A-->B");
    const { container } = render(() => <MarkdownView text={text()} streaming />);
    expect(counts.mermaid).toBe(0);
    setText("```mermaid\ngraph TD; A-->B\n```");
    expect(counts.mermaid).toBe(1);
    const node = container.querySelector("[data-mock-mermaid]");
    for (const t of ["tail", "tail grows", "tail grows more"]) setText("```mermaid\ngraph TD; A-->B\n```\n\n" + t);
    expect(counts.mermaid).toBe(1);
    expect(counts.mermaidDisposed).toBe(0);
    expect(container.querySelector("[data-mock-mermaid]")).toBe(node);
  });
  it("mounts CodeBlock once when a code fence closes while streaming", () => {
    const [text, setText] = createSignal("```ts\nconst a = 1");
    render(() => <MarkdownView text={text()} streaming />);
    expect(counts.mounted).toBe(0);
    setText("```ts\nconst a = 1\n```");
    expect(counts.mounted).toBe(1);
  });
});
