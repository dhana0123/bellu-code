import { cleanup, render, screen, waitFor, fireEvent } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
const client = vi.hoisted(() => ({ highlight: undefined as undefined | ((c: string, l: string) => Promise<string | null>) }));
vi.mock("./highlight-client", async (orig) => {
  const actual = await orig<typeof import("./highlight-client")>();
  return {
    ...actual,
    getHighlightClient: vi.fn(() => {
      const real = actual.getHighlightClient();
      return { ...real, highlight: (c: string, l: string) => (client.highlight ? client.highlight(c, l) : real.highlight(c, l)) };
    }),
  };
});
import { MarkdownView } from "../markdown-view";
import { CodeBlock } from "./code-block";
import { highlight } from "./highlight";
import { getHighlightClient } from "./highlight-client";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  client.highlight = undefined;
  vi.mocked(getHighlightClient).mockClear();
});

describe("highlight", () => {
  it("returns null for unsupported languages", async () => {
    expect(await highlight("x", "klingon")).toBeNull();
    expect(await highlight("x", "__proto__")).toBeNull();
  });
  it("escapes markup and keeps the text unchanged", async () => {
    const code = 'const a = "<b>&</b>";\nreturn a;';
    const html = await highlight(code, "ts");
    expect(html).toContain("--shiki-dark");
    const el = document.createElement("div");
    el.innerHTML = html!;
    expect(el.querySelector("b")).toBeNull();
    expect(el.textContent).toBe(code);
  }, 30000);
});

describe("CodeBlock", () => {
  it("highlights a supported language without changing the text", async () => {
    const code = "const x = 1;";
    const { container } = render(() => <CodeBlock code={code} lang="typescript" />);
    expect(container.textContent).toContain(code);
    await waitFor(() => expect(container.querySelector("[data-highlighted] .shiki")).not.toBeNull(), { timeout: 20000 });
    expect(container.querySelector("[data-highlighted]")!.textContent).toBe(code);
  }, 30000);

  it("stays plain for an unsupported language", async () => {
    const { container } = render(() => <CodeBlock code="hello" lang="klingon" />);
    await Promise.resolve();
    expect(container.querySelector("[data-highlighted]")).toBeNull();
    expect(container.querySelector("pre code")!.textContent).toBe("hello");
    expect(container.querySelector("[data-code-lang]")!.textContent).toBe("klingon");
  });

  it("copies the exact code and shows Copied", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    render(() => <CodeBlock code={"a\n b"} lang="klingon" />);
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toBe("Copied"));
    expect(writeText).toHaveBeenCalledWith("a\n b");
  });

  it("shows Copy failed when the clipboard rejects", async () => {
    vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn().mockRejectedValue(new Error("no")) } });
    render(() => <CodeBlock code="a" />);
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toBe("Copy failed"));
  });

  it("shows the client's highlighted output", async () => {
    const spy = vi.fn().mockResolvedValue('<pre class="shiki"><code>via-client</code></pre>');
    client.highlight = spy;
    const { container } = render(() => <CodeBlock code="x = 1" lang="python" />);
    await waitFor(() => expect(container.querySelector("[data-highlighted] .shiki")).not.toBeNull());
    expect(spy).toHaveBeenCalledWith("x = 1", "python");
    expect(container.querySelector("[data-highlighted]")!.textContent).toBe("via-client");
  });

  it("highlights through the fallback path when no Worker exists (jsdom)", async () => {
    expect(typeof Worker).toBe("undefined");
    const { container } = render(() => <CodeBlock code="const y = 2;" lang="ts" />);
    await waitFor(() => expect(container.querySelector("[data-highlighted] .shiki")).not.toBeNull(), { timeout: 20000 });
    expect(container.querySelector("[data-highlighted]")!.textContent).toBe("const y = 2;");
  }, 30000);

  it("does not request highlighting without a language", () => {
    const spy = vi.fn().mockResolvedValue(null);
    client.highlight = spy;
    render(() => <CodeBlock code="plain" />);
    expect(spy).not.toHaveBeenCalled();
  });

  it("makes no request for a streaming open fence, then one once it closes", async () => {
    const spy = vi.fn().mockResolvedValue(null);
    client.highlight = spy;
    const [text, setText] = createSignal("```ts\nconst a = 1");
    render(() => <MarkdownView text={text()} streaming />);
    expect(spy).not.toHaveBeenCalled();
    setText("```ts\nconst a = 1\n```");
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(1));
  });
});
