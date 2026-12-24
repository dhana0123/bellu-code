import { ThemeProvider } from "@bellucode/ui";
import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  DEFAULT_SETTINGS,
  LEGACY_THINKING_KEY,
  SETTINGS_KEY,
  timelineSettings,
  updateTimelineSettings,
} from "../session/logic/timeline-settings";
import { AppearancePage } from "./appearance";

function reset() {
  updateTimelineSettings(() => ({ ...DEFAULT_SETTINGS }));
}

function mount() {
  return render(() => (
    <ThemeProvider>
      <AppearancePage />
    </ThemeProvider>
  ));
}

function row(id: string): HTMLElement {
  const el = document.querySelector<HTMLElement>(`[data-setting='${id}']`);
  if (!el) throw new Error(`missing row ${id}`);
  return el;
}

function buttons(scope: ParentNode, attr: string): HTMLButtonElement[] {
  return Array.from(scope.querySelectorAll<HTMLButtonElement>(`[${attr}]`));
}

function pressed(scope: ParentNode, attr: string): string[] {
  return buttons(scope, attr)
    .filter((b) => b.getAttribute("aria-pressed") === "true")
    .map((b) => b.getAttribute(attr) ?? "");
}

function button(scope: ParentNode, attr: string, value: string): HTMLButtonElement {
  const el = scope.querySelector<HTMLButtonElement>(`[${attr}='${value}']`);
  if (!el) throw new Error(`missing ${attr}=${value}`);
  return el;
}

describe("AppearancePage Timeline section", () => {
  beforeEach(() => {
    localStorage.clear();
    reset();
  });
  afterEach(() => {
    cleanup();
    localStorage.clear();
  });

  it("orders the Timeline rows as Thinking, Tool grouping, Verbosity, then the rest (Req 3.1)", () => {
    mount();
    const ids = Array.from(document.querySelectorAll("[data-setting^='timeline-']")).map((e) => e.getAttribute("data-setting"));
    expect(ids).toEqual([
      "timeline-thinking",
      "timeline-grouping",
      "timeline-verbosity",
      "timeline-turn-diffs",
      "timeline-background",
      "timeline-width",
    ]);
  });
  it("shows the Thinking, Tool grouping and Verbosity rows with OpenCode labels and descriptions (Req 3.2-3.4)", () => {
    mount();
    const cases: [string, string, string, string[]][] = [
      ["timeline-thinking", "data-thinking-choice", "Whether model thinking is shown in the chat", ["Hide", "Show"]],
      ["timeline-grouping", "data-grouping-choice", "Whether consecutive reads and searches are grouped", ["None", "Auto"]],
      ["timeline-verbosity", "data-verbosity-choice", "How much tool activity is shown in the chat", ["Low", "Medium", "High"]],
    ];
    for (const [id, attr, desc, labels] of cases) {
      const r = row(id);
      expect(r.textContent).toContain(desc);
      expect(buttons(r, attr).map((b) => b.textContent)).toEqual(labels);
    }
    expect(pressed(row("timeline-thinking"), "data-thinking-choice")).toEqual(["hide"]);
    expect(pressed(row("timeline-grouping"), "data-grouping-choice")).toEqual(["auto"]);
    expect(pressed(row("timeline-verbosity"), "data-verbosity-choice")).toEqual(["low"]);
  });
  it("updates the store and the pressed option after a click (Req 3.6)", () => {
    mount();
    fireEvent.click(button(row("timeline-thinking"), "data-thinking-choice", "hide"));
    fireEvent.click(button(row("timeline-grouping"), "data-grouping-choice", "none"));
    fireEvent.click(button(row("timeline-verbosity"), "data-verbosity-choice", "high"));
    expect(timelineSettings()).toMatchObject({ thinking: "hide", grouping: "none", verbosity: "high" });
    expect(pressed(row("timeline-thinking"), "data-thinking-choice")).toEqual(["hide"]);
    expect(pressed(row("timeline-grouping"), "data-grouping-choice")).toEqual(["none"]);
    expect(pressed(row("timeline-verbosity"), "data-verbosity-choice")).toEqual(["high"]);
    expect(JSON.parse(localStorage.getItem(SETTINGS_KEY) ?? "{}")).toMatchObject({ thinking: "hide", grouping: "none", verbosity: "high" });
    expect(localStorage.getItem(LEGACY_THINKING_KEY)).toBeNull();
  });
  it("does not show the preset selector or the removed category rows (Req 3.7)", () => {
    mount();
    for (const id of ["preset", "shell", "edit", "subagents", "notices", "tools", "commentary"]) {
      expect(document.querySelector(`[data-setting='timeline-${id}']`)).toBeNull();
    }
    expect(document.querySelector("[data-preset-choice]")).toBeNull();
    expect(document.querySelector("[data-placement-choice]")).toBeNull();
    expect(document.querySelector("[data-details-choice]")).toBeNull();
    const text = document.body.textContent ?? "";
    for (const label of ["Detail preset", "Shell", "Edits", "Subagents", "Notices", "Other tools", "Commentary"]) {
      expect(text).not.toContain(label);
    }
  });
  it("binds the Changed files per turn switch to showTurnDiffs, off by default (Req 12.1)", () => {
    mount();
    const sw = screen.getByRole("switch", { name: "Changed files per turn" });
    expect(row("timeline-turn-diffs").contains(sw)).toBe(true);
    expect(sw.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(sw);
    expect(timelineSettings().showTurnDiffs).toBe(true);
    expect(sw.getAttribute("aria-checked")).toBe("true");
  });

  it("offers Off, Left, Center, Right for background activity with Left by default (Req 13.1)", () => {
    mount();
    const r = row("timeline-background");
    expect(buttons(r, "data-background-choice").map((b) => b.textContent)).toEqual(["Off", "Left", "Center", "Right"]);
    expect(pressed(r, "data-background-choice")).toEqual(["left"]);
    fireEvent.click(button(r, "data-background-choice", "right"));
    expect(timelineSettings().backgroundActivity).toBe("right");
    expect(pressed(r, "data-background-choice")).toEqual(["right"]);
  });

  it("offers Focused, Comfortable, Wide for timeline width with Comfortable by default (Req 14.1)", () => {
    mount();
    const r = row("timeline-width");
    expect(buttons(r, "data-width-choice").map((b) => b.textContent)).toEqual(["Focused", "Comfortable", "Wide"]);
    expect(pressed(r, "data-width-choice")).toEqual(["comfortable"]);
    fireEvent.click(button(r, "data-width-choice", "wide"));
    expect(timelineSettings().timelineWidth).toBe("wide");
    expect(pressed(r, "data-width-choice")).toEqual(["wide"]);
  });

  it("reflects store changes made outside the page", () => {
    mount();
    updateTimelineSettings((s) => ({ ...s, timelineWidth: "focused" }));
    expect(pressed(row("timeline-width"), "data-width-choice")).toEqual(["focused"]);
  });
});
