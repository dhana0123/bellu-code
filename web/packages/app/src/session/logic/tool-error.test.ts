import { describe, expect, it } from "vitest";
import { describeToolError } from "./tool-error";
describe("describeToolError", () => {
  it("titles a non-zero shell exit code", () => {
    const r = describeToolError({ tool: "shell", error: "boom", metadata: { exit: 2 } });
    expect(r).toEqual({ title: "Command failed (exit 2)", message: "boom" });
  });
  it("titles a shell timeout and hints a larger timeout", () => {
    const r = describeToolError({ tool: "shell", error: "Command timed out after 2m0s.", metadata: { timeout: true, exit: 137 } });
    expect(r.title).toBe("Command timed out");
    expect(r.hint).toBe("Rerun with a larger timeout");
  });
  it("titles a rejection and shows no hint", () => {
    const r = describeToolError({ tool: "edit", error: "rejected by user" });
    expect(r).toEqual({ title: "Rejected", message: "rejected by user" });
  });
  it("hints a larger timeout for any timeout error", () => {
    expect(describeToolError({ tool: "grep", error: "Search timed out after 30 seconds." }).hint).toBe("Rerun with a larger timeout");
  });
  it("hints re-reading when edit text is not found or ambiguous", () => {
    const hint = "Read the file again, then retry with more surrounding text";
    expect(describeToolError({ tool: "edit", error: "Could not find oldString in a.go. It must match exactly." }).hint).toBe(hint);
    expect(describeToolError({ tool: "edit", error: "Found 3 matches for oldString, but expected exactly one." }).hint).toBe(hint);
    expect(describeToolError({ tool: "edit", error: "File not found: a.go" }).hint).toBeUndefined();
  });
  it("hints retry for webfetch and websearch failures", () => {
    for (const tool of ["webfetch", "websearch"]) expect(describeToolError({ tool, error: "HTTP 500" }).hint).toBe("Retry later or change the query");
  });
  it("falls back to '<tool> failed' with no hint", () => {
    expect(describeToolError({ tool: "read", error: "nope" })).toEqual({ title: "read failed", message: "nope" });
  });
});
