import { cleanup, render, screen, waitFor, fireEvent } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CodeBlock } from "./code-block";
import { highlight } from "./highlight";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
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
});
