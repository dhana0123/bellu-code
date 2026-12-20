import type { Event, SessionDiff } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ChangesPanel } from "./changes-panel";
afterEach(cleanup);

const DIFF: SessionDiff = {
  mode: "git",
  files: [
    { path: "src/a.go", status: "modified", additions: 2, deletions: 1, patch: "@@ -1 +1,2 @@\n-old\n+new\n+more\n" },
    { path: "img.png", status: "added", additions: 0, deletions: 0, binary: true },
  ],
};

function mount(diff: (id: string, q: unknown) => Promise<SessionDiff>, summary?: (id: string) => Promise<{ summary: string; model: string }>) {
  let emit: (e: Event) => void = () => {};
  const client = {
    subscribe: (o: { onEvent: (e: Event) => void }) => {
      emit = o.onEvent;
      return () => {};
    },
    session: { diff, summary },
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <ChangesPanel sessionId="s" />
    </AppEventsProvider>
  ));
  return { emit: (e: Event) => emit(e) };
}

describe("ChangesPanel", () => {
  it("lists the changed files with totals and opens a patch", async () => {
    const diff = vi.fn(async () => DIFF);
    mount(diff);
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    expect(diff).toHaveBeenCalledWith("s", { patch: true });
    expect(screen.getByText(/2 files changed/)).toBeTruthy();
    // Files start open.
    expect(screen.getByText("+new")).toBeTruthy();
    expect(screen.getByText("Binary file")).toBeTruthy();
    // A row's header closes and reopens it.
    fireEvent.click(screen.getByText("src/a.go"));
    expect(screen.queryByText("+new")).toBeNull();
    // Collapse all closes every file; Expand all opens them again.
    fireEvent.click(screen.getByRole("button", { name: "Collapse all files" }));
    expect(screen.queryByText("Binary file")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Expand all files" }));
    expect(screen.getByText("+new")).toBeTruthy();
    expect(screen.getByText("Binary file")).toBeTruthy();
  });

  it("explains when change tracking is off", async () => {
    mount(async () => ({ mode: "disabled", files: [] }));
    await waitFor(() => expect(screen.getByText(/Change tracking is off/)).toBeTruthy());
  });

  it("reloads on session.diff for its session only", async () => {
    const diff = vi.fn(async () => DIFF);
    const { emit } = mount(diff);
    await waitFor(() => expect(diff).toHaveBeenCalledTimes(1));
    emit({ id: 1, type: "session.diff", data: { session_id: "other", message_id: "m", files: [] } } as unknown as Event);
    emit({ id: 2, type: "session.diff", data: { session_id: "s", message_id: "m", files: [] } } as unknown as Event);
    await waitFor(() => expect(diff).toHaveBeenCalledTimes(2));
  });
  it("writes a summary of the session on request", async () => {
    const summary = vi.fn(async () => ({ summary: "Fixed the login redirect in src/a.go.", model: "a/m" }));
    mount(async () => DIFF, summary);
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    fireEvent.click(document.querySelector("[data-summarize]")!);
    await waitFor(() => expect(document.querySelector("[data-summary]")?.textContent).toContain("Fixed the login redirect"));
    expect(summary).toHaveBeenCalledWith("s");
  });
});
