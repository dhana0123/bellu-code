import type { Message, Part } from "@bellucode/client";
import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { SessionSearch } from "./search";
const msg = (id: string, seq: number): Message => ({ id, role: "user", seq, session_id: "s", time_created: 1 }) as Message;
const text = (m: string, t: string): Part =>
  ({ id: `p${m}`, message_id: m, ordinal: 0, type: "text", data: { text: t }, session_id: "s", time_created: 1, time_updated: 1 }) as Part;
const ms = [msg("a", 0), msg("b", 1), msg("c", 2)];
const parts = { a: [text("a", "foo one")], b: [text("b", "nothing")], c: [text("c", "foo two")] };
function setup(reveal = vi.fn(() => true)) {
  const r = render(() => {
    let root: HTMLElement | undefined;
    return (
      <section ref={root} data-screen>
        <button data-before>before</button>
        <div data-timeline>
          {ms.map((m) => (
            <article data-message-id={m.id} />
          ))}
        </div>
        <SessionSearch root={() => root} messages={ms} parts={parts} reveal={reveal} />
      </section>
    );
  });
  const before = r.container.querySelector<HTMLElement>("[data-before]")!;
  before.focus();
  return { ...r, before, reveal };
}
const openBar = (before: HTMLElement) => fireEvent.keyDown(before, { key: "f", ctrlKey: true });
const type = async (c: HTMLElement, q: string) => {
  fireEvent.input(c.querySelector("input")!, { target: { value: q } });
  await waitFor(() => expect(c.querySelector("[data-search-count]")!.textContent).not.toBe(""));
};
const count = (c: HTMLElement) => c.querySelector("[data-search-count]")!.textContent;
beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn();
});
describe("SessionSearch", () => {
  it("opens on Ctrl+F, prevents the browser find bar, and focuses the input", async () => {
    const { container, before } = setup();
    expect(container.querySelector("[role=search]")).toBeNull();
    const ev = new KeyboardEvent("keydown", { key: "f", ctrlKey: true, bubbles: true, cancelable: true });
    before.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    expect(container.querySelector("[role=search]")).not.toBeNull();
    await waitFor(() => expect(document.activeElement).toBe(container.querySelector("input")));
  });
  it("Escape closes and restores the previous focus", async () => {
    const { container, before } = setup();
    openBar(before);
    await waitFor(() => expect(document.activeElement).toBe(container.querySelector("input")));
    fireEvent.keyDown(container.querySelector("input")!, { key: "Escape" });
    expect(container.querySelector("[role=search]")).toBeNull();
    expect(document.activeElement).toBe(before);
  });
  it("shows 'k of N' and wraps around with Enter / Shift+Enter and the buttons", async () => {
    const { container, before } = setup();
    openBar(before);
    await type(container, "foo");
    const input = container.querySelector("input")!;
    expect(count(container)).toBe("1 of 2");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(count(container)).toBe("2 of 2");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(count(container)).toBe("1 of 2");
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true });
    expect(count(container)).toBe("2 of 2");
    fireEvent.click(container.querySelector("[aria-label='Next match']")!);
    expect(count(container)).toBe("1 of 2");
    fireEvent.click(container.querySelector("[aria-label='Previous match']")!);
    expect(count(container)).toBe("2 of 2");
  });
  it("shows 'No results' when nothing matches", async () => {
    const { container, before } = setup();
    openBar(before);
    await type(container, "zzz");
    expect(count(container)).toBe("No results");
    expect(container.querySelector("[data-search-count]")!.getAttribute("aria-live")).toBe("polite");
  });
  it("reveals the match's message, then scrolls its article into view", async () => {
    const [mounted, setMounted] = createSignal(false);
    const reveal = vi.fn((id: string) => {
      setMounted(true);
      return id.length > 0;
    });
    const { container, before } = setup(reveal);
    openBar(before);
    await type(container, "foo");
    expect(reveal).toHaveBeenCalledWith("a");
    expect(mounted()).toBe(true);
    const scroll = Element.prototype.scrollIntoView as ReturnType<typeof vi.fn>;
    expect(scroll.mock.contexts.at(-1)).toBe(container.querySelector("[data-message-id='a']"));
    fireEvent.keyDown(container.querySelector("input")!, { key: "Enter" });
    expect(reveal).toHaveBeenLastCalledWith("c");
    expect(scroll.mock.contexts.at(-1)).toBe(container.querySelector("[data-message-id='c']"));
  });
});
