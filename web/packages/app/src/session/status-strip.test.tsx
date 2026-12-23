import type { Part } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { type BackgroundActivity, DEFAULT_SETTINGS, timelineSettings, updateTimelineSettings } from "./logic/timeline-settings";
import { StatusStrip } from "./status-strip";

afterEach(() => {
  cleanup();
  updateTimelineSettings(() => DEFAULT_SETTINGS);
});

const tool = (id: string, name: string, status: string, metadata?: Record<string, unknown>): Part =>
  ({ id, message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1, time_updated: 1, data: { tool: name, status, input: {}, ...(metadata ? { metadata } : {}) } }) as unknown as Part;

const client = (background: unknown[] = []) =>
  ({
    subscribe: () => () => {},
    session: { background: async () => ({ data: background }) },
  }) as unknown as BelluClient;

const mount = (props: { parts?: Part[]; busy?: boolean; background?: unknown[] }) =>
  render(() => (
    <AppEventsProvider client={client(props.background)}>
      <StatusStrip sessionId="s" parts={props.parts ?? []} busy={props.busy ?? false} />
    </AppEventsProvider>
  ));

describe("StatusStrip", () => {
  it("hides the todo pill when there are no todos", () => {
    mount({ parts: [tool("a", "read", "completed")] });
    expect(document.querySelector("[data-todo-pill]")).toBeNull();
  });

  it("shows counts and expands the todo list", () => {
    const todos = [
      { content: "one", status: "completed" },
      { content: "two", status: "in_progress" },
    ];
    mount({ parts: [tool("a", "todo", "completed", { todos })] });
    const pill = document.querySelector("[data-todo-pill]")!;
    expect(pill.textContent).toContain("1/2");
    expect(document.querySelector("[data-todo-list]")).toBeNull();
    fireEvent.click(pill);
    expect(document.querySelectorAll("[data-todo-item]").length).toBe(2);
  });

  it("shows the activity chip while busy and Thinking without a tool", () => {
    mount({ busy: true });
    expect(document.querySelector("[data-activity-label]")!.textContent).toBe("Thinking");
  });

  it("names the running tool and hides the chip when idle", () => {
    mount({ busy: true, parts: [tool("a", "read", "running")] });
    expect(document.querySelector("[data-activity-label]")!.textContent).toBe("Reading");
    cleanup();
    mount({ busy: false });
    expect(document.querySelector("[data-activity-chip]")).toBeNull();
  });

  it("links running subagents to their sessions", () => {
    mount({ parts: [tool("a", "subagent", "running", { session_id: "child1" })] });
    expect(document.querySelector("[data-subagent='child1']")!.getAttribute("href")).toBe("/session/child1");
  });

  it("is a polite status region that contains the background indicator", async () => {
    mount({ background: [{ session_id: "c1", parent_session_id: "s", agent: "explore" }] });
    const strip = document.querySelector("[data-component='status-strip']")!;
    expect(strip.getAttribute("role")).toBe("status");
    expect(strip.getAttribute("aria-live")).toBe("polite");
    await waitFor(() => expect(strip.querySelector("[data-component='background-indicator']")).toBeTruthy());
    expect(screen.getByText("@explore")).toBeTruthy();
  });
});

const bg = [{ session_id: "c1", parent_session_id: "s", agent: "explore" }];
const mountAligned = (align?: BackgroundActivity, parts: Part[] = []) =>
  render(() => (
    <AppEventsProvider client={client(bg)}>
      <StatusStrip sessionId="s" parts={parts} busy={true} align={align} />
    </AppEventsProvider>
  ));
const row = () => document.querySelector<HTMLElement>("[data-background-row]");
describe("StatusStrip background activity (Req 13.2-13.6)", () => {
  const cases: [Exclude<BackgroundActivity, "off">, string][] = [
    ["left", "justify-start"],
    ["center", "justify-center"],
    ["right", "justify-end"],
  ];
  for (const [align, cls] of cases) {
    it(`places the indicator in a full-width ${cls} row for ${align}`, async () => {
      mountAligned(align);
      await waitFor(() => expect(row()?.querySelector("[data-component='background-indicator']")).toBeTruthy());
      expect(row()!.dataset.align).toBe(align);
      expect(row()!.classList.contains(cls)).toBe(true);
      expect(row()!.classList.contains("w-full")).toBe(true);
      expect(row()!.querySelector("[data-background-child='c1']")!.getAttribute("href")).toBe("/session/c1");
    });
  }
  it("with off renders no background row but keeps the todo pill, subagent bar and activity chip", async () => {
    const parts = [
      tool("t", "todo", "completed", { todos: [{ content: "one", status: "pending" }] }),
      tool("a", "subagent", "running", { session_id: "child1" }),
    ];
    mountAligned("off", parts);
    // Let the background list load resolve so a hidden indicator would have had a chance to show.
    await new Promise((r) => setTimeout(r, 0));
    expect(row()).toBeNull();
    expect(document.querySelector("[data-component='background-indicator']")).toBeNull();
    expect(document.querySelector("[data-todo-pill]")).toBeTruthy();
    expect(document.querySelector("[data-subagent-bar]")).toBeTruthy();
    expect(document.querySelector("[data-activity-chip]")).toBeTruthy();
  });
  it("falls back to timelineSettings().backgroundActivity and follows changes live", async () => {
    expect(timelineSettings().backgroundActivity).toBe("left");
    mountAligned(undefined);
    await waitFor(() => expect(row()?.querySelector("[data-component='background-indicator']")).toBeTruthy());
    expect(row()!.dataset.align).toBe("left");
    updateTimelineSettings((s) => ({ ...s, backgroundActivity: "right" }));
    expect(row()!.dataset.align).toBe("right");
    expect(row()!.classList.contains("justify-end")).toBe(true);
    updateTimelineSettings((s) => ({ ...s, backgroundActivity: "off" }));
    expect(row()).toBeNull();
    updateTimelineSettings((s) => ({ ...s, backgroundActivity: "center" }));
    expect(row()!.dataset.align).toBe("center");
    await waitFor(() => expect(row()?.querySelector("[data-component='background-indicator']")).toBeTruthy());
  });
  it("an explicit align prop wins over the setting", async () => {
    updateTimelineSettings((s) => ({ ...s, backgroundActivity: "off" }));
    mountAligned("center");
    await waitFor(() => expect(row()?.dataset.align).toBe("center"));
  });
});
