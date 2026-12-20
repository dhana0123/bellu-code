import { cleanup, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { DiffView } from "./diff-view";
import { patchToViewLines } from "./logic/diff";

afterEach(cleanup);

describe("DiffView", () => {
  it("leaves out the file header lines and keeps the hunk and its lines", () => {
    const patch = "diff --git a/go.mod b/go.mod\nindex 1..2 100644\n--- a/go.mod\n+++ b/go.mod\n@@ -49,1 +49,1 @@\n-x v0.62.0\n+x v0.64.0\n";
    const { container } = render(() => <DiffView lines={patchToViewLines(patch)} />);
    const kinds = [...container.querySelectorAll("[data-diff-line]")].map((n) => n.getAttribute("data-diff-line"));
    expect(kinds).toEqual(["hunk", "del", "add"]);
    expect(container.textContent).not.toContain("+++ b/go.mod");
    expect(container.querySelector('[data-diff-line="add"] [data-gutter="new"]')?.textContent).toBe("49");
  });
  it("keeps other meta lines such as renames", () => {
    const { container } = render(() => <DiffView lines={[{ kind: "meta", text: "renamed from a.go" }]} />);
    expect(container.textContent).toContain("renamed from a.go");
  });
});
