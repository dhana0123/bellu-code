import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { describe, expect, it } from "vitest";
import { ThoughtBlock } from "./thought-block";

const part = (data: unknown): Part => ({ id: "r", message_id: "m", ordinal: 0, type: "reasoning", data, session_id: "s", time_created: 1000, time_updated: 1000 });

describe("ThoughtBlock", () => {
  it("treats a part without time_end as done once the message is complete", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "hmm" })} streaming={false} />);
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought");
  });
  it("shows Thinking… with a spinner while streaming, collapsed", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "hmm" })} />);
    expect(container.textContent).toContain("Thinking…");
    expect(container.querySelector("[data-thought-spinner]")).not.toBeNull();
    expect(container.querySelector("button")?.getAttribute("aria-expanded")).toBe("false");
  });
  it("shows the duration once time_end is set and toggles", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "hmm", time_start: 1000, time_end: 3500 })} />);
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought 2.5s");
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
  it("renders nothing for completed empty text", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "", time_end: 2000 })} />);
    expect(container.querySelector('[data-part="reasoning"]')).toBeNull();
  });
  it("swaps the streaming header for the completed one and keeps the expansion", () => {
    const [p, setP] = createSignal(part({ text: "hmm", time_start: 1000 }));
    const { container } = render(() => <ThoughtBlock part={p()} />);
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thinking…");
    setP(part({ text: "hmm more", time_start: 1000, time_end: 3500 }));
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought 2.5s");
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    expect(container.querySelector("button")?.getAttribute("aria-expanded")).toBe("true");
  });
  it("shows a streaming block with empty text", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "" })} />);
    expect(container.querySelector('[data-part="reasoning"]')).not.toBeNull();
  });
});
