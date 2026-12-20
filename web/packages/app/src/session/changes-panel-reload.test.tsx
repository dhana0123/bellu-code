import type { Event, SessionDiff } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ChangesPanel, keepUnchanged } from "./changes-panel";
import { resetReviewStores } from "./review-store";

const DIFF = (): SessionDiff => ({
  mode: "git",
  files: [{ path: "src/a.go", status: "modified", additions: 1, deletions: 1, patch: "@@ -1 +1 @@\n-old\n+new\n" }],
});

beforeEach(() => {
  sessionStorage.clear();
  resetReviewStores();
});
afterEach(cleanup);

describe("ChangesPanel reloads", () => {
  it("keeps the open row and the comment being written when the session updates, then sends it", async () => {
    let emit: (e: Event) => void = () => undefined;
    const diff = vi.fn(async () => DIFF());
    const prompt = vi.fn(async () => ({}));
    const client = {
      subscribe: (h: { onEvent: (e: Event) => void }) => {
        emit = h.onEvent;
        return () => undefined;
      },
      session: { diff, prompt },
    } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ChangesPanel sessionId="s" />
      </AppEventsProvider>
    ));
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    fireEvent.click(screen.getByRole("switch", { name: "Review mode" }));
    fireEvent.click(screen.getByLabelText("Comment on new line 1"));
    fireEvent.input(screen.getByLabelText("Review comment"), { target: { value: "use v0.65" } });

    // A running session sends updates; each one reloads the diff.
    emit({ type: "session.updated", data: { session: { id: "s" } } } as unknown as Event);
    await waitFor(() => expect(diff).toHaveBeenCalledTimes(2));
    await new Promise((r) => setTimeout(r, 0));
    const box = screen.getByLabelText("Review comment") as HTMLTextAreaElement;
    expect(box.value).toBe("use v0.65");

    fireEvent.click(document.querySelector("[data-comment-save]")!);
    const send = document.querySelector<HTMLButtonElement>("[data-send-comments]")!;
    expect(send.disabled).toBe(false);
    fireEvent.click(send);
    await waitFor(() => expect(prompt).toHaveBeenCalledTimes(1));
    const body = (prompt.mock.calls[0] as unknown as [string, { text: string }] | undefined)?.[1];
    expect(body?.text).toContain("use v0.65");
  });

  it("reuses unchanged file objects and replaces changed ones", () => {
    const a = DIFF().files![0]!;
    const b = { ...a, path: "b.go" };
    const next = keepUnchanged([a, b], [{ ...a }, { ...b, additions: 2 }]);
    expect(next[0]).toBe(a);
    expect(next[1]).not.toBe(b);
  });
});
