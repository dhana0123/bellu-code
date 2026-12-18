import { describe, expect, test } from "vitest";
import type { PartView } from "../parts";
import { classify, failedCount, summarize } from "./tool-summary";

const t = (tool: string, status = "completed"): Extract<PartView, { kind: "tool" }> => ({ kind: "tool", id: tool + status, tool, status, input: "" });

describe("tool-summary", () => {
  test("classify", () => {
    for (const n of ["read", "list", "glob", "grep", "webfetch", "websearch", "seek"]) expect(classify(n)).toBe("explored");
    for (const n of ["shell", "edit", "mcp_x"]) expect(classify(n)).toBe("run");
  });
  test("summarize mixes explored and run", () => {
    expect(summarize([t("read"), t("read"), t("grep"), t("shell")])).toBe("Explored 2 files, 1 search · Ran 1 tool");
    expect(summarize([t("grep"), t("glob"), t("edit"), t("shell")])).toBe("Explored 2 searches · Ran 2 tools");
  });
  test("summarize single-kind groups", () => {
    expect(summarize([t("read"), t("read")])).toBe("Explored 2 files");
    expect(summarize([t("shell"), t("edit")])).toBe("Ran 2 tools");
    expect(summarize([])).toBe("");
  });
  test("failedCount", () => {
    expect(failedCount([t("read", "error"), t("shell"), t("edit", "error")])).toBe(2);
  });
});
