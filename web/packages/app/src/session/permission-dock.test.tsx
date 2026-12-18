import type { PermissionRequest } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { PermissionDock, requestsForSession } from "./permission-dock";

afterEach(cleanup);

describe("requestsForSession", () => {
  it("keeps only the requests of the session", () => {
    const all = {
      a: { id: "a", session_id: "s1", tool: "shell", target: "ls" },
      b: { id: "b", session_id: "s2", tool: "edit", target: "x" },
    };
    expect(requestsForSession(all, "s1").map((p) => p.id)).toEqual(["a"]);
  });
});

describe("PermissionDock", () => {
  const request: PermissionRequest = { id: "r1", session_id: "s", tool: "shell", target: "ls" };
  const mount = (reply: () => Promise<unknown>) =>
    render(() => (
      <AppEventsProvider client={{ subscribe: () => () => {}, permission: { reply } } as unknown as BelluClient}>
        <PermissionDock sessionId="s" requests={[request]} />
      </AppEventsProvider>
    ));

  it("shows the tool and target and replies allow-once", async () => {
    const reply = vi.fn(async () => ({}));
    mount(reply);
    expect(screen.getByText("shell")).toBeTruthy();
    expect(screen.getByText("ls")).toBeTruthy();
    fireEvent.click(screen.getByText("Allow once"));
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "r1", { reply: "allow-once" }));
  });

  it("replies reject from the deny button", async () => {
    const reply = vi.fn(async () => ({}));
    mount(reply);
    fireEvent.click(screen.getByText("Reject"));
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "r1", { reply: "reject" }));
  });

  it("sends a rejection with a note for the agent", async () => {
    const reply = vi.fn(async () => ({}));
    mount(reply);
    fireEvent.click(screen.getByText("Reject with note…"));
    const box = screen.getByLabelText("Note for the agent") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "  use a branch  " } });
    fireEvent.click(screen.getByText("Reject with note"));
    await waitFor(() => expect(reply).toHaveBeenCalledWith("s", "r1", { reply: "reject", message: "use a branch" }));
  });
});
