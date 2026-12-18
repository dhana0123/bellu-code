import type { Message, Part } from "@bellucode/client";
import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { describe, expect, it, vi } from "vitest";
import { Navigator } from "./navigator";

const user = (id: string, seq: number, changed_files?: string[]): Message =>
  ({ id, role: "user", seq, session_id: "s", time_created: 1, changed_files }) as Message;
const text = (m: string, t: string): Part =>
  ({ id: `p${m}`, message_id: m, ordinal: 0, type: "text", data: { text: t }, session_id: "s", time_created: 1, time_updated: 1 }) as Part;
const many = (n: number) => Array.from({ length: n }, (_, i) => user(`u${i}`, i));
const partsFor = (ms: Message[]) => Object.fromEntries(ms.map((m) => [m.id, [text(m.id, `prompt ${m.id}`)]]));

describe("Navigator", () => {
  it("renders nothing visible with fewer than two user messages", () => {
    const ms = many(1);
    const { container } = render(() => <Navigator messages={ms} parts={partsFor(ms)} reveal={() => true} />);
    expect(container.querySelector("[data-nav-mark]")).toBeNull();
    expect(container.querySelector("nav[data-navigator]")).toBeNull();
  });

  it("shows marks from two user messages, hidden under lg", () => {
    const ms = many(2);
    const { container } = render(() => <Navigator messages={ms} parts={partsFor(ms)} reveal={() => true} />);
    const nav = container.querySelector("nav[aria-label='Prompts']")!;
    expect(nav.className).toContain("hidden");
    expect(nav.className).toContain("lg:flex");
    expect(container.querySelectorAll("[data-nav-mark]").length).toBe(2);
  });

  it("card has a 200-char prompt preview and up to 5 files plus +N more", () => {
    const ms = [user("a", 0, ["1", "2", "3", "4", "5", "6", "7"]), user("b", 1)];
    const parts = { a: [text("a", "x".repeat(300))], b: [text("b", "hi")] };
    const { container } = render(() => <Navigator messages={ms} parts={parts} reveal={() => true} />);
    const card = container.querySelector("[data-nav-card]")!;
    expect(card.querySelector("p")!.textContent).toBe("x".repeat(200));
    expect(card.querySelectorAll("li").length).toBe(6);
    expect(card.textContent).toContain("+2 more");
    expect(container.querySelectorAll("[data-nav-card]")[1]!.querySelector("li")).toBeNull();
  });

  it("click reveals the message, then scrolls to and focuses its article", async () => {
    const ms = many(3);
    const [mounted, setMounted] = createSignal(false);
    const reveal = vi.fn((id: string) => {
      setMounted(true);
      return id.length > 0;
    });
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    const { container } = render(() => (
      <section>
        <div data-timeline>{mounted() && <article data-message-id="u0" tabindex="-1" />}</div>
        <Navigator messages={ms} parts={partsFor(ms)} reveal={reveal} />
      </section>
    ));
    expect(container.querySelector("article")).toBeNull();
    fireEvent.click(container.querySelector("[data-nav-mark='u0']")!);
    expect(reveal).toHaveBeenCalledWith("u0");
    await waitFor(() => expect(scrollIntoView).toHaveBeenCalled());
    expect(document.activeElement).toBe(container.querySelector("article"));
    expect(container.querySelector("[data-nav-mark='u0']")!.getAttribute("aria-current")).toBe("true");
  });

  it("does not scroll when reveal reports an unknown message", async () => {
    const ms = many(2);
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    const { container } = render(() => <Navigator messages={ms} parts={partsFor(ms)} reveal={() => false} />);
    fireEvent.click(container.querySelector("[data-nav-mark='u1']")!);
    await new Promise((r) => setTimeout(r, 30));
    expect(scrollIntoView).not.toHaveBeenCalled();
  });
});
