import type { Message, Part } from "@bellucode/client";
import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SessionSearch } from "./search";
import { highlightMatches } from "./search-highlight";

const msg = (id: string, seq: number): Message => ({ id, role: "user", seq, session_id: "s", time_created: 1 }) as Message;
const text = (m: string, t: string): Part =>
  ({ id: `p${m}`, message_id: m, ordinal: 0, type: "text", data: { text: t }, session_id: "s", time_created: 1, time_updated: 1 }) as Part;
const ms = [msg("a", 0), msg("c", 1)];
const parts = { a: [text("a", "Foo one foo")], c: [text("c", "foo two")] };
const bodies: Record<string, string> = { a: "Foo one foo", c: "foo two" };

class FakeHighlight {
  ranges: Range[];
  constructor(...ranges: Range[]) {
    this.ranges = ranges;
  }
}
const store = new Map<string, FakeHighlight>();

function setup() {
  const r = render(() => {
    let root: HTMLElement | undefined;
    return (
      <section ref={root}>
        <button data-before>before</button>
        <div data-timeline>
          {ms.map((m) => (
            <article data-message-id={m.id}>
              <p>{bodies[m.id]}</p>
            </article>
          ))}
        </div>
        <SessionSearch root={() => root} messages={ms} parts={parts} reveal={() => true} />
      </section>
    );
  });
  fireEvent.keyDown(r.container.querySelector("[data-before]")!, { key: "f", ctrlKey: true });
  return r;
}
const type = async (c: HTMLElement, q: string) => {
  fireEvent.input(c.querySelector("input")!, { target: { value: q } });
  await waitFor(() => expect(c.querySelector("[data-search-count]")!.textContent).not.toBe(""));
};

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn();
  store.clear();
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("search highlighting", () => {
  it("registers all and current ranges, then clears them on close", async () => {
    vi.stubGlobal("Highlight", FakeHighlight);
    vi.stubGlobal("CSS", { highlights: { set: (k: string, v: FakeHighlight) => store.set(k, v), delete: (k: string) => store.delete(k) } });
    const r = setup();
    await type(r.container, "foo");
    await waitFor(() => expect(store.get("bellu-search")?.ranges).toHaveLength(3));
    expect(store.get("bellu-search")!.ranges.map((x) => x.toString())).toEqual(["Foo", "foo", "foo"]);
    expect(store.get("bellu-search-current")!.ranges.map((x) => x.toString())).toEqual(["Foo"]);
    fireEvent.keyDown(r.container.querySelector("input")!, { key: "Enter" });
    await waitFor(() => expect(store.get("bellu-search-current")!.ranges[0]!.toString()).toBe("foo"));
    fireEvent.keyDown(r.container.querySelector("input")!, { key: "Escape" });
    await waitFor(() => expect(store.size).toBe(0));
  });

  it("keeps navigation and the match count working when the API is unavailable", async () => {
    vi.stubGlobal("CSS", {});
    expect("highlights" in CSS).toBe(false);
    const r = setup();
    await type(r.container, "foo");
    const count = () => r.container.querySelector("[data-search-count]")!.textContent;
    expect(count()).toContain("1");
    expect(count()).toContain("3");
    fireEvent.keyDown(r.container.querySelector("input")!, { key: "Enter" });
    await waitFor(() => expect(count()).toContain("2"));
    expect(() => highlightMatches(r.container, [], -1)).not.toThrow();
  });
});
