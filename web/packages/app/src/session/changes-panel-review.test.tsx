import type { SessionDiff } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ChangesPanel } from "./changes-panel";
import type { ReviewComment } from "./logic/review";
import { resetReviewStores, reviewStoreFor } from "./review-store";

const DIFF: SessionDiff = {
  mode: "git",
  files: [{ path: "src/a.go", status: "modified", additions: 1, deletions: 1, patch: "@@ -1 +1 @@\n-old\n+new\n" }],
};
const COMMENT: ReviewComment = { path: "src/a.go", side: "new", line: 1, lineText: "new", text: "rename this" };

beforeEach(() => {
  sessionStorage.clear();
  resetReviewStores();
});
afterEach(cleanup);

function mount(prompt: (id: string, body: unknown) => Promise<unknown>, busy = false) {
  const client = {
    subscribe: () => () => {},
    session: { diff: async () => DIFF, prompt },
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <ChangesPanel sessionId="s" busy={() => busy} />
    </AppEventsProvider>
  ));
}
const send = () => document.querySelector<HTMLButtonElement>("[data-send-comments]")!;
const toggle = () => screen.getByRole("switch", { name: "Review mode" });

describe("ChangesPanel review mode", () => {
  it("toggles review mode and shows comment controls only while on", async () => {
    mount(async () => ({}));
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    fireEvent.click(screen.getByText("src/a.go"));
    expect(document.querySelector("[data-comment-add]")).toBeNull();
    fireEvent.click(toggle());
    expect(toggle().getAttribute("aria-checked")).toBe("true");
    expect(document.querySelector("[data-comment-add]")).not.toBeNull();
  });

  it("disables Send comments when there are no comments", async () => {
    mount(async () => ({}));
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    expect(send().disabled).toBe(true);
    expect(send().textContent).toContain("Send comments (0)");
  });

  it("adds a comment through the diff, counts it and persists it per session", async () => {
    mount(async () => ({}));
    await waitFor(() => expect(screen.getByText("src/a.go")).toBeTruthy());
    fireEvent.click(screen.getByText("src/a.go"));
    fireEvent.click(toggle());
    fireEvent.click(screen.getByLabelText("Comment on new line 1"));
    fireEvent.input(screen.getByLabelText("Review comment"), { target: { value: "why?" } });
    fireEvent.click(document.querySelector("[data-comment-save]")!);
    expect(send().disabled).toBe(false);
    expect(send().textContent).toContain("Send comments (1)");
    expect(document.querySelector("[data-comment-count]")?.textContent).toContain("1 comment");
    expect(JSON.parse(sessionStorage.getItem("bellu:review:s")!)[0].text).toBe("why?");
  });

  it("sends one prompt with steer delivery when idle, then clears comments and review mode", async () => {
    const prompt = vi.fn(async () => ({}));
    reviewStoreFor("s").setComments([COMMENT]);
    reviewStoreFor("s").setReviewMode(true);
    mount(prompt);
    await waitFor(() => expect(send().disabled).toBe(false));
    fireEvent.click(send());
    await waitFor(() => expect(prompt).toHaveBeenCalledTimes(1));
    const [id, body] = prompt.mock.calls[0] as unknown as [string, { text: string; delivery: string }];
    expect(id).toBe("s");
    expect(body.delivery).toBe("steer");
    expect(body.text).toContain("rename this");
    await waitFor(() => expect(send().disabled).toBe(true));
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(reviewStoreFor("s").comments()).toEqual([]);
  });

  it("queues the prompt while the session is busy", async () => {
    const prompt = vi.fn(async () => ({}));
    reviewStoreFor("s").setComments([COMMENT]);
    mount(prompt, true);
    await waitFor(() => expect(send().disabled).toBe(false));
    fireEvent.click(send());
    await waitFor(() => expect(prompt).toHaveBeenCalled());
    expect((prompt.mock.calls[0] as unknown as [string, { delivery: string }])[1].delivery).toBe("queue");
  });

  it("keeps comments and review mode and shows the error when sending fails", async () => {
    reviewStoreFor("s").setComments([COMMENT]);
    reviewStoreFor("s").setReviewMode(true);
    mount(async () => {
      throw new Error("offline");
    });
    await waitFor(() => expect(send().disabled).toBe(false));
    fireEvent.click(send());
    await waitFor(() => expect(screen.getByRole("alert")).toBeTruthy());
    expect(reviewStoreFor("s").comments()).toEqual([COMMENT]);
    expect(toggle().getAttribute("aria-checked")).toBe("true");
    expect(send().disabled).toBe(false);
  });

  it("marks comments outdated when the diff no longer has their line", async () => {
    reviewStoreFor("s").setComments([{ ...COMMENT, lineText: "gone" }]);
    mount(async () => ({}));
    await waitFor(() => expect(reviewStoreFor("s").comments()[0]?.outdated).toBe(true));
    expect(reviewStoreFor("s").comments()).toHaveLength(1);
  });
});
