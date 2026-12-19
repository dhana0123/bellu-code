import type { Part } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { StatusStrip } from "./status-strip";

afterEach(cleanup);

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
    expect(document.querySelector("[data-activity-chip]")!.textContent).toBe("Thinking");
  });

  it("names the running tool and hides the chip when idle", () => {
    mount({ busy: true, parts: [tool("a", "read", "running")] });
    expect(document.querySelector("[data-activity-chip]")!.textContent).toBe("read");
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
