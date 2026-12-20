import type { SessionDiff } from "@bellucode/client";
import { cleanup, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ChangesPanel } from "./changes-panel";
import { resetReviewStores } from "./review-store";

afterEach(() => {
  cleanup();
  resetReviewStores();
});

describe("ChangesPanel outside files", () => {
  it("lists an edit outside the session folder with its label and diff", async () => {
    const diff: SessionDiff = {
      mode: "git",
      files: [
        {
          path: "/home/u/other/go.mod",
          status: "modified",
          additions: 1,
          deletions: 1,
          outside: true,
          patch: "--- a/home/u/other/go.mod\n+++ b/home/u/other/go.mod\n@@ -4,1 +4,1 @@\n-\tx v0.62.0\n+\tx v0.64.0\n",
        },
      ],
    };
    const client = { subscribe: () => () => {}, session: { diff: async () => diff } } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ChangesPanel sessionId="s" />
      </AppEventsProvider>
    ));
    const row = await waitFor(() => {
      const el = document.querySelector<HTMLElement>('[data-change="/home/u/other/go.mod"]');
      expect(el).not.toBeNull();
      return el!;
    });
    expect(row.querySelector("[data-change-outside]")?.textContent).toBe("outside folder");
    expect(screen.queryByText("No changes yet.")).toBeNull();
    await waitFor(() => expect(row.textContent).toContain("x v0.64.0"));
  });
});
