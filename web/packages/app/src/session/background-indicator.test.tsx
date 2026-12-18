import type { Event } from "@bellucode/client";
import { cleanup, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { BackgroundIndicator } from "./background-indicator";
import { applyBackgroundEvent, backgroundLabel } from "./logic/background";

afterEach(cleanup);

const started = (parent: string, child: string): Event =>
  ({ id: 1, type: "subagent.background.started", data: { parent_session_id: parent, session_id: child, agent: "explore" } }) as unknown as Event;
const ended = (parent: string, child: string): Event =>
  ({ id: 2, type: "subagent.background.ended", data: { parent_session_id: parent, session_id: child, agent: "explore", outcome: "completed" } }) as unknown as Event;

describe("background helpers", () => {
  it("tracks the children of one parent", () => {
    let list = applyBackgroundEvent([], "p", started("p", "c1"));
    list = applyBackgroundEvent(list, "p", started("other", "c2"));
    list = applyBackgroundEvent(list, "p", started("p", "c1"));
    expect(list.map((c) => c.session_id)).toEqual(["c1"]);
    expect(applyBackgroundEvent(list, "p", ended("p", "c1"))).toEqual([]);
    expect(backgroundLabel(1)).toBe("1 subagent running in the background");
    expect(backgroundLabel(2)).toBe("2 subagents running in the background");
  });
});

describe("BackgroundIndicator", () => {
  it("shows running children from the list and the events", async () => {
    let emit: (e: Event) => void = () => {};
    const client = {
      subscribe: (o: { onEvent: (e: Event) => void }) => {
        emit = o.onEvent;
        return () => {};
      },
      session: { background: async () => ({ data: [{ session_id: "c1", parent_session_id: "p", agent: "general" }] }) },
    } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <BackgroundIndicator sessionId="p" />
      </AppEventsProvider>
    ));
    await waitFor(() => expect(screen.getByText("1 subagent running in the background")).toBeTruthy());
    emit(started("p", "c2"));
    await waitFor(() => expect(screen.getByText("2 subagents running in the background")).toBeTruthy());
    expect(screen.getByText("@explore").getAttribute("href")).toBe("/session/c2");
    emit(ended("p", "c1"));
    emit(ended("p", "c2"));
    await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  });
});
