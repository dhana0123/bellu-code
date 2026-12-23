import { ThemeProvider } from "@bellucode/ui";
import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  DEFAULT_SETTINGS,
  LEGACY_THINKING_KEY,
  SETTINGS_KEY,
  setPlacement,
  timelineSettings,
  updateTimelineSettings,
} from "../session/logic/timeline-settings";
import { AppearancePage } from "./appearance";

function reset() {
  updateTimelineSettings(() => ({ ...DEFAULT_SETTINGS, detail: structuredClone(DEFAULT_SETTINGS.detail) }));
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

function choices(scope: ParentNode, attr: string): string[] {
  return buttons(scope, attr).map((b) => b.getAttribute(attr) ?? "");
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

  it("offers the five presets in order and selects Compact by default (Req 9.1)", () => {
    mount();
    const presetRow = row("timeline-preset");
    expect(buttons(presetRow, "data-preset-choice").map((b) => b.textContent)).toEqual([
      "Everything",
      "Detailed",
      "Compact",
      "Quiet",
      "Messages",
    ]);
    expect(pressed(presetRow, "data-preset-choice")).toEqual(["compact"]);
    expect(presetRow.querySelector("[data-preset-custom]")).toBeNull();
  });

  it("picking a preset applies it to the store and the controls", () => {
    mount();
    fireEvent.click(button(row("timeline-preset"), "data-preset-choice", "everything"));
    expect(pressed(row("timeline-preset"), "data-preset-choice")).toEqual(["everything"]);
    expect(timelineSettings().detail.tools.placement).toBe("separate");
    expect(pressed(row("timeline-shell"), "data-details-choice")).toEqual(["expanded"]);
    expect(JSON.parse(localStorage.getItem(SETTINGS_KEY) ?? "{}").detail.shell.placement).toBe("separate");
  });

  it("shows Custom as a derived label with no preset selected (Req 9.9, 9.10)", () => {
    mount();
    fireEvent.click(button(row("timeline-tools"), "data-placement-choice", "separate"));
    const presetRow = row("timeline-preset");
    expect(presetRow.querySelector("[data-preset-custom]")?.textContent?.trim()).toBe("Custom");
    expect(pressed(presetRow, "data-preset-choice")).toEqual([]);
    expect(choices(presetRow, "data-preset-choice")).not.toContain("custom");
    expect(presetRow.querySelector("button[data-preset-custom]")).toBeNull();
  });

  it("shows a Placement control for every category with the stored value (Req 10.1)", () => {
    updateTimelineSettings((s) => setPlacement(s, "notices", "hidden"));
    mount();
    const expected: Record<string, string> = {
      shell: "grouped",
      edit: "grouped",
      thinking: "grouped",
      subagents: "separate",
      notices: "hidden",
      tools: "grouped",
      commentary: "separate",
    };
    for (const [c, value] of Object.entries(expected)) {
      const r = row(`timeline-${c}`);
      expect(choices(r, "data-placement-choice")).toEqual(["separate", "grouped", "hidden"]);
      expect(pressed(r, "data-placement-choice")).toEqual([value]);
    }
  });

  it("shows a Details control only for shell, edit and thinking (Req 10.2)", () => {
    mount();
    for (const c of ["shell", "edit", "thinking"]) {
      const r = row(`timeline-${c}`);
      expect(choices(r, "data-details-choice")).toEqual(["expanded", "collapsed"]);
      expect(pressed(r, "data-details-choice")).toEqual(["collapsed"]);
    }
    for (const c of ["subagents", "notices", "tools", "commentary"]) {
      expect(buttons(row(`timeline-${c}`), "data-details-choice")).toHaveLength(0);
    }
  });

  it("disables Details while Placement is hidden and keeps the stored value (Req 10.3)", () => {
    mount();
    const r = row("timeline-thinking");
    fireEvent.click(button(r, "data-details-choice", "expanded"));
    expect(timelineSettings().detail.thinking.details).toBe("expanded");
    fireEvent.click(button(r, "data-placement-choice", "hidden"));
    for (const b of buttons(r, "data-details-choice")) expect(b.disabled).toBe(true);
    fireEvent.click(button(r, "data-details-choice", "collapsed"));
    expect(timelineSettings().detail.thinking.details).toBe("expanded");
    fireEvent.click(button(r, "data-placement-choice", "separate"));
    for (const b of buttons(r, "data-details-choice")) expect(b.disabled).toBe(false);
    expect(pressed(r, "data-details-choice")).toEqual(["expanded"]);
  });

  it("has no standalone Thinking control and never writes the legacy key (Req 11.8)", () => {
    mount();
    const thinkingRows = document.querySelectorAll("[data-setting*='thinking']");
    expect(Array.from(thinkingRows).map((e) => e.getAttribute("data-setting"))).toEqual(["timeline-thinking"]);
    fireEvent.click(button(row("timeline-thinking"), "data-placement-choice", "hidden"));
    fireEvent.click(button(row("timeline-preset"), "data-preset-choice", "everything"));
    expect(localStorage.getItem(LEGACY_THINKING_KEY)).toBeNull();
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
