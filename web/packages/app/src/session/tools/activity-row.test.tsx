import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { createSignal, Show } from "solid-js";
import { describe, expect, it, vi } from "vitest";
import { createExpansionMemory, ExpansionContext } from "../logic/expansion";
import type { Row } from "../logic/rows";
import { PartRow } from "../part-row";
import { ActivityRow } from "./activity-row";
import { FollowContext } from "../follow-context";
type ActivityData = Extract<Row, { kind: "activity" }>;
const tool = (id: string, name: string, status: string, extra: Record<string, unknown> = {}): Part => ({
  id, message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {}, ...extra }, session_id: "s", time_created: 1, time_updated: 1,
});
const thought = (id: string): Part => ({
  id, message_id: "m", ordinal: 0, type: "reasoning", data: { text: "hmm", time_start: 1, time_end: 2 }, session_id: "s", time_created: 1, time_updated: 1,
});
const row = (parts: Part[], pinned: Part[] = []): ActivityData => ({
  kind: "activity",
  parts,
  pinned,
  children: parts.map((part) => ({ kind: part.type === "reasoning" ? "thought" : "tool", part }) as Row),
});
const renderRows = (rows: Row[], streaming?: boolean) => rows.map((r) => ("part" in r ? <PartRow part={r.part} streaming={streaming} /> : null));
const toggle = (c: HTMLElement) => c.querySelector("[data-activity-row] > button") as HTMLButtonElement;
const mount = (data: ActivityData, streaming?: boolean) => render(() => <ActivityRow row={data} renderRows={renderRows} streaming={streaming} />);
describe("ActivityRow", () => {
  it("is closed by default, shows the count label, and toggles", () => {
    const { container } = mount(row([tool("a", "shell", "completed"), tool("b", "shell", "completed"), tool("c", "edit", "completed"), thought("d")]));
    expect(container.querySelector("[data-activity-summary]")?.textContent).toBe("2 commands, 1 edit, 1 thought");
    expect(container.querySelector("[data-activity-row]")?.getAttribute("data-state")).toBe("closed");
    expect(toggle(container).getAttribute("aria-expanded")).toBe("false");
    expect(container.querySelector("[data-activity-spinner]")).toBeNull();
    toggle(container).click();
    expect(container.querySelector("[data-activity-row]")?.getAttribute("data-state")).toBe("open");
    expect(toggle(container).getAttribute("aria-expanded")).toBe("true");
  });
  it("shows the busy label and a spinner while closed and an item runs", () => {
    const { container } = mount(row([tool("a", "shell", "running")]), true);
    expect(container.querySelector("[data-activity-summary]")?.textContent).toBe("Running command…");
    expect(container.querySelector("[data-activity-spinner]")).not.toBeNull();
    toggle(container).click();
    expect(container.querySelector("[data-activity-spinner]")).toBeNull();
  });
  it("labels a pending tool as Preparing", () => {
    const { container } = mount(row([tool("a", "grep", "pending")]), true);
    expect(container.querySelector("[data-activity-summary]")?.textContent).toBe("Preparing grep…");
  });
  it("renders its children through renderRows", () => {
    const { container } = mount(row([tool("a", "shell", "completed"), thought("d")]));
    expect(container.querySelectorAll('[data-part="tool"]')).toHaveLength(1);
    expect(container.querySelectorAll('[data-part="reasoning"]')).toHaveLength(1);
  });
  it("remembers its state under activity:<firstId> across a remount", () => {
    const memory = createExpansionMemory();
    const data = row([tool("a", "shell", "completed")]);
    const [mounted, setMounted] = createSignal(true);
    const { container } = render(() => (
      <ExpansionContext.Provider value={memory}>
        <Show when={mounted()}>
          <ActivityRow row={data} renderRows={renderRows} />
        </Show>
      </ExpansionContext.Provider>
    ));
    toggle(container).click();
    expect(memory.get("activity:a")).toBe(true);
    setMounted(false);
    setMounted(true);
    expect(toggle(container).getAttribute("aria-expanded")).toBe("true");
  });
  it("shows a pinned part below the header while closed", () => {
    const p = tool("p", "shell", "awaiting_permission");
    const { container } = mount(row([tool("a", "shell", "completed"), p], [p]));
    expect(container.querySelectorAll('[data-activity-pinned] [data-part="tool"]')).toHaveLength(1);
  });
  it("shows a pinned part once, among the children, while open", () => {
    const p = tool("p", "shell", "awaiting_permission");
    const { container } = mount(row([tool("a", "shell", "completed"), p], [p]));
    toggle(container).click();
    expect(container.querySelector("[data-activity-pinned]")).toBeNull();
    expect(container.querySelectorAll('[data-part="tool"]')).toHaveLength(2);
  });
  it("shows a pinned failed tool in a closed row as a collapsed danger row that expands on a click", () => {
    const f = tool("f", "glob", "error", { error: "boom", input: { pattern: "*" } });
    const { container } = mount(row([tool("a", "shell", "completed"), f], [f]));
    const pinned = container.querySelector("[data-activity-pinned]") as HTMLElement;
    expect(pinned.querySelector("[data-inline-row]")?.className).toContain("text-danger");
    expect(pinned.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(pinned.querySelector("[data-error-toggle]")!);
    expect(pinned.querySelector('[data-part="tool-error"]')).not.toBeNull();
  });
});

describe("ActivityRow follow anchor", () => {
  it("runs the toggle through the provided anchor with the pressed header", () => {
    const anchor = vi.fn((_h: HTMLElement, run: () => void) => run());
    const { container } = render(() => <FollowContext.Provider value={anchor}>{<ActivityRow row={row([tool("a", "shell", "completed"), tool("b", "edit", "completed")])} renderRows={renderRows} />}</FollowContext.Provider>);
    const btn = container.querySelector("[data-activity-row] > button") as HTMLButtonElement;
    btn.click();
    expect(anchor).toHaveBeenCalledTimes(1);
    expect(anchor.mock.calls[0][0]).toBe(btn);
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
  it("still toggles without a provider", () => {
    const { container } = render(() => <ActivityRow row={row([tool("a", "shell", "completed"), tool("b", "edit", "completed")])} renderRows={renderRows} />);
    const btn = container.querySelector("[data-activity-row] > button") as HTMLButtonElement;
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
});
