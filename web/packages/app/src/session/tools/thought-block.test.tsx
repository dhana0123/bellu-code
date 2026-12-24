import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { beforeEach, describe, expect, it } from "vitest";
import { createExpansionMemory, ExpansionContext } from "../logic/expansion";
import { setDetails, updateTimelineSettings, type Details } from "../logic/timeline-settings";
import { ThoughtBlock, thoughtTopic } from "./thought-block";

const part = (data: unknown): Part => ({ id: "r", message_id: "m", ordinal: 0, type: "reasoning", data, session_id: "s", time_created: 1000, time_updated: 1000 });

const setThinkingDetails = (d: Details) => updateTimelineSettings((s) => setDetails(s, "thinking", d));

describe("ThoughtBlock", () => {
  beforeEach(() => setThinkingDetails("collapsed"));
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
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought 2s");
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
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought 2s");
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    expect(container.querySelector("button")?.getAttribute("aria-expanded")).toBe("true");
  });
  it("opens by default when the Thinking setting is Expanded; a later change leaves a mounted block alone", () => {
    setThinkingDetails("expanded");
    const { container } = render(() => <ThoughtBlock part={part({ text: "hmm" })} />);
    const btn = container.querySelector("button") as HTMLButtonElement;
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    setThinkingDetails("collapsed");
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
  it("shows a streaming block with empty text", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "" })} />);
    expect(container.querySelector('[data-part="reasoning"]')).not.toBeNull();
  });

  // Req 5.7: redacted blocks show a label only, stay closed and cannot be toggled.
  it("renders a redacted block as a closed label with no body, chevron or spinner", () => {
    setThinkingDetails("expanded");
    const { container } = render(() => <ThoughtBlock part={part({ redacted: true, text: "" })} />);
    const block = container.querySelector('[data-part="reasoning"]') as HTMLElement;
    expect(block).not.toBeNull();
    expect(block.hasAttribute("data-redacted")).toBe(true);
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Redacted thinking");
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    expect(container.querySelector("svg")).toBeNull();
    expect(container.querySelector("[aria-hidden]")).toBeNull();
    const btn = container.querySelector("button") as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    expect(btn.hasAttribute("aria-expanded")).toBe(false);
  });

  // Req 7.5: no elapsed time while in progress.
  it("shows no elapsed time while in progress even with time_start set", () => {
    const { container } = render(() => <ThoughtBlock part={part({ text: "hmm", time_start: 1000 })} streaming />);
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thinking…");
    expect(container.querySelector("[data-thought-spinner]")).not.toBeNull();
  });

  // Req 7.8: a reload renders stored parts with their recorded duration and no spinner.
  it("renders a stored part after reload with its recorded duration", () => {
    const { container } = render(() => (
      <ThoughtBlock part={part({ text: "stored", time_start: 1000, time_end: 4000 })} streaming={false} />
    ));
    expect(container.querySelector("[data-thought-label]")?.textContent).toBe("Thought 3s");
    expect(container.querySelector("[data-thought-spinner]")).toBeNull();
    expect(container.textContent).toContain("stored");
  });

  // Req 10.14, 11.9: the user's toggle is kept across a Details change and a remount.
  it("keeps the user's toggle across a Details change and remount via expansion memory", () => {
    const memory = createExpansionMemory();
    const mount = () =>
      render(() => (
        <ExpansionContext.Provider value={memory}>
          <ThoughtBlock part={part({ text: "hmm", time_end: 2000 })} />
        </ExpansionContext.Provider>
      ));
    const first = mount();
    const btn = first.container.querySelector("button") as HTMLButtonElement;
    expect(btn.getAttribute("aria-expanded")).toBe("false");
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    setThinkingDetails("collapsed");
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    first.unmount();
    const second = mount();
    expect(second.container.querySelector("button")?.getAttribute("aria-expanded")).toBe("true");
    second.unmount();
  });

  it("uses the Details setting current at mount when the part has no remembered choice", () => {
    const memory = createExpansionMemory();
    const mount = () =>
      render(() => (
        <ExpansionContext.Provider value={memory}>
          <ThoughtBlock part={part({ text: "hmm", time_end: 2000 })} />
        </ExpansionContext.Provider>
      ));
    const first = mount();
    expect(first.container.querySelector("button")?.getAttribute("aria-expanded")).toBe("false");
    first.unmount();
    setThinkingDetails("expanded");
    const second = mount();
    expect(second.container.querySelector("button")?.getAttribute("aria-expanded")).toBe("true");
    second.unmount();
  });
  // Req 16: topic from a leading bold heading.
  const label = (text: string, extra: object = {}) => {
    const { container } = render(() => <ThoughtBlock part={part({ text, ...extra })} />);
    return container.querySelector("[data-thought-label]")?.textContent;
  };
  it("shows Thinking - <topic> while streaming with a complete heading", () => {
    expect(label("**Planning the fix**\nbody")).toBe("Thinking - Planning the fix");
  });
  it("shows plain Thinking without a heading", () => {
    expect(label("just thoughts **later**")).toBe("Thinking…");
  });
  it("shows plain Thinking while the heading is incomplete", () => {
    expect(label("**Planning the")).toBe("Thinking…");
  });
  it("limits a multi-line heading to one line", () => {
    expect(thoughtTopic("**Planning\n  the   fix**\nbody")).toBe("Planning the fix");
    expect(thoughtTopic("****")).toBeUndefined();
  });
  it("keeps the elapsed header once done", () => {
    expect(label("**Topic**\nx", { time_start: 1000, time_end: 3500 })).toBe("Thought 2s");
  });
});
