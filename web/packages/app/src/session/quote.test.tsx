import type { Message, Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { Timeline } from "./timeline";

const done = (id: string, seq: number): Message => ({ id, role: "assistant", seq, session_id: "s", time_created: 1, time_completed: 2 });
const text = (id: string, message_id: string, t: string): Part => ({
  id, message_id, ordinal: 0, type: "text", data: { text: t }, session_id: "s", time_created: 1, time_updated: 1,
});

/** Selects [from, to) of the first text node under `el` whose content contains `needle`. */
function selectIn(el: Node, needle: string, from: number, to: number) {
  const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
  let node = walker.nextNode() as Text | null;
  while (node && !node.data.includes(needle)) node = walker.nextNode() as Text | null;
  if (!node) throw new Error(`no text node with ${needle}`);
  const range = document.createRange();
  range.setStart(node, from);
  range.setEnd(node, to);
  const sel = window.getSelection()!;
  sel.removeAllRanges();
  sel.addRange(range);
  document.dispatchEvent(new Event("selectionchange"));
}

afterEach(() => window.getSelection()?.removeAllRanges());

describe("Quote action", () => {
  const setup = (parts: Record<string, Part[]>, messages = [done("a", 1)]) => {
    const seen: string[] = [];
    const r = render(() => <Timeline messages={messages} parts={parts} onQuote={(t) => seen.push(t)} />);
    return { ...r, seen };
  };

  it("quotes the full message when nothing is selected", () => {
    const { getByRole, seen } = setup({ a: [text("p", "a", "  hello world  ")] });
    fireEvent.click(getByRole("button", { name: "Quote" }));
    expect(seen).toEqual(["hello world"]);
  });

  it("quotes only the selection inside the message", () => {
    const { container, getByRole, seen } = setup({ a: [text("p", "a", "hello world")] });
    selectIn(container.querySelector('[data-message-id="a"]')!, "hello", 6, 11);
    fireEvent.click(getByRole("button", { name: "Quote" }));
    expect(seen).toEqual(["world"]);
  });

  it("ignores a selection in another message and quotes its own text", () => {
    const { container, getAllByRole, seen } = setup(
      { a: [text("p", "a", "first reply")], b: [text("q", "b", "second reply")] },
      [done("a", 1), done("b", 2)],
    );
    selectIn(container.querySelector('[data-message-id="a"]')!, "first", 0, 5);
    fireEvent.click(getAllByRole("button", { name: "Quote" })[1]);
    expect(seen).toEqual(["second reply"]);
  });

  it("drops an empty-after-trim quote", () => {
    const { getByRole, seen } = setup({ a: [text("p", "a", "   ")] });
    fireEvent.click(getByRole("button", { name: "Quote" }));
    expect(seen).toEqual([]);
  });

  it("shows a popover for a selection inside an assistant message that quotes just the selection", async () => {
    const { container, findByRole, seen } = setup({ a: [text("p", "a", "hello world")] });
    selectIn(container.querySelector('[data-message-id="a"]')!, "hello", 0, 5);
    fireEvent.click(await findByRole("button", { name: "Quote selection" }));
    expect(seen).toEqual(["hello"]);
    expect(container.querySelector("[data-quote-popover]")).toBeNull();
  });

  it("shows no popover for a whitespace-only selection", () => {
    const { container } = setup({ a: [text("p", "a", "hello world")] });
    selectIn(container.querySelector('[data-message-id="a"]')!, "hello", 5, 6);
    expect(container.querySelector("[data-quote-popover]")).toBeNull();
  });
});
