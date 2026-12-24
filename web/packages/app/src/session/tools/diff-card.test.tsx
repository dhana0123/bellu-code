import type { Part, SessionDiff } from "@bellucode/client";
import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../../events/provider";
import { describePart } from "../parts";
import { ChangesPanel } from "../changes-panel";
import { resetReviewStores, reviewStoreFor } from "../review-store";
import { ToolCall } from "./tool-call";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

afterEach(cleanup);

function mount(tool: string, input: unknown, diff?: (id: string, q: unknown) => Promise<SessionDiff>) {
  const part: Part = {
    id: "t", message_id: "msg1", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 2000,
    data: { tool, status: "completed", input, output: "ok" },
  };
  const view = describePart(part) as ToolView;
  const R = rendererFor(tool);
  const client = { subscribe: () => () => {}, session: { diff } } as unknown as BelluClient;
  return render(() => (
    <AppEventsProvider client={client}>
      <R part={part} view={view} sessionId="s" />
    </AppEventsProvider>
  )).container;
}

const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i}`).join("\n");

describe("DiffCard via EditRenderer", () => {
  it("caps at 40 lines and expands with Show N more", () => {
    const c = mount("write", { path: "a.ts", content: lines(55) });
    expect(c.querySelectorAll("[data-diff-line]").length).toBe(40);
    expect(c.querySelector("[data-diff-added]")?.textContent).toBe("+55");
    const more = c.querySelector("[data-diff-more]")!;
    expect(more.textContent).toContain("Show 15 more");
    fireEvent.click(more);
    expect(c.querySelectorAll("[data-diff-line]").length).toBe(55);
    expect(c.querySelector("[data-diff-more]")).toBeNull();
  });

  it("shows counts for edit and one card per patch file", () => {
    const e = mount("edit", { path: "a.ts", oldString: "a\nb", newString: "c" });
    expect(e.querySelector("[data-diff-added]")?.textContent).toBe("+1");
    expect(e.querySelector("[data-diff-removed]")?.textContent).toBe("-2");
    const p = mount("patch", { patchText: "*** Begin Patch\n*** Add File: x.ts\n+hi\n*** Add File: y.ts\n+yo\n*** End Patch" });
    expect(p.querySelectorAll('[data-part="diff"]').length).toBe(2);
  });

  it("fetches the full file diff for the part's message", async () => {
    const diff = vi.fn(async () => ({ mode: "git", files: [{ path: "a.ts", status: "modified", additions: 1, deletions: 0, patch: "@@ -4 +4,2 @@\n ctx\n+added\n" }] }) as SessionDiff);
    const c = mount("edit", { path: "a.ts", oldString: "x", newString: "y" }, diff);
    fireEvent.click(c.querySelector("[data-diff-full]")!);
    await waitFor(() => expect(c.querySelector('[data-diff-line="ctx"]')).not.toBeNull());
    expect(diff).toHaveBeenCalledWith("s", { message_id: "msg1", patch: true });
    expect(c.querySelector('[data-diff-line="add"] [data-gutter="new"]')?.textContent).toBe("5");
  });

  it("says full diff is not available when disabled or the file is missing", async () => {
    const off = mount("write", { path: "a.ts", content: "x" }, async () => ({ mode: "disabled", files: [] }));
    fireEvent.click(off.querySelector("[data-diff-full]")!);
    await waitFor(() => expect(off.querySelector("[data-diff-unavailable]")?.textContent).toContain("Full diff not available"));
    const missing = mount("write", { path: "a.ts", content: "x" }, async () => ({ mode: "git", files: [{ path: "other.ts", status: "modified", additions: 0, deletions: 0, patch: "@@ -1 +1 @@\n-a\n+b\n" }] }));
    fireEvent.click(missing.querySelector("[data-diff-full]")!);
    await waitFor(() => expect(missing.querySelector("[data-diff-unavailable]")).not.toBeNull());
  });

  it("falls back to Generic on malformed input", () => {
    for (const [tool, input] of [["write", "not json{"], ["edit", { path: "a" }], ["patch", { patchText: "garbage" }]] as const) {
      const c = mount(tool, input);
      expect(c.querySelector('[data-part="diff"]')).toBeNull();
      expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
    }
  });
});

describe("DiffCard review comments", () => {
  it("a comment added in the full-file view shows in the Changes panel count", async () => {
    sessionStorage.clear();
    resetReviewStores();
    const sd: SessionDiff = { mode: "git", files: [{ path: "a.ts", status: "modified", additions: 1, deletions: 0, patch: "@@ -4 +4,2 @@\n ctx\n+added\n" }] };
    const part: Part = {
      id: "t", message_id: "msg1", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 2000,
      data: { tool: "edit", status: "completed", input: { path: "a.ts", oldString: "x", newString: "y" }, output: "ok" },
    };
    const view = describePart(part) as ToolView;
    const R = rendererFor("edit");
    const client = { subscribe: () => () => {}, session: { diff: async () => sd } } as unknown as BelluClient;
    const { container } = render(() => (
      <AppEventsProvider client={client}>
        <R part={part} view={view} sessionId="s" />
        <ChangesPanel sessionId="s" busy={() => false} />
      </AppEventsProvider>
    ));
    reviewStoreFor("s").setReviewMode(true);
    fireEvent.click(container.querySelector("[data-diff-full]")!);
    await waitFor(() => expect(container.querySelector("[data-comment-add]")).not.toBeNull());
    fireEvent.click(container.querySelector("[data-comment-add]")!);
    fireEvent.input(container.querySelector("[aria-label='Review comment']")!, { target: { value: "hmm" } });
    fireEvent.click(container.querySelector("[data-comment-save]")!);
    expect(reviewStoreFor("s").comments()).toHaveLength(1);
    expect(container.querySelector("[data-send-comments]")?.textContent).toContain("Send comments (1)");
  });
});

describe("failed write and edit", () => {
  it.each([["write", { path: "a.ts", content: "x" }], ["edit", { path: "a.ts", oldString: "a", newString: "b" }]])("%s shows a danger header and no diff card until clicked", (tool, input) => {
    const part: Part = {
      id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1, time_updated: 2,
      data: { tool, status: "error", input: JSON.stringify(input), error: "boom" },
    };
    const c = render(() => <ToolCall part={part} view={describePart(part) as ToolView} />).container;
    expect((c.querySelector("[data-block-header]") ?? c.querySelector("[data-inline-row]"))?.className).toContain("text-danger");
    expect(c.querySelector("[data-diff-header]")).toBeNull();
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).not.toBeNull();
  });
});
