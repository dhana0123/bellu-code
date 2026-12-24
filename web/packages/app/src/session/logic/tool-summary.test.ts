import { describe, expect, test } from "vitest";
import type { PartView } from "../parts";
import { explorationLabel, failedCount } from "./tool-summary";

const t = (tool: string, status = "completed"): Extract<PartView, { kind: "tool" }> => ({ kind: "tool", id: tool + status, tool, status, input: "" });

describe("tool-summary", () => {
  test("failedCount", () => {
    expect(failedCount([t("read", "error"), t("shell"), t("edit", "error")])).toBe(2);
  });
  test("explorationLabel examples", () => {
    const e = (tool: string, status = "completed") => ({ tool, status });
    expect(explorationLabel([e("read"), e("read"), e("grep"), e("glob"), e("webfetch")])).toBe("Explored: 2 reads, 2 searches, 1 fetch");
    expect(explorationLabel([e("webfetch"), e("webfetch"), e("list"), e("seek", "running")])).toBe("Exploring: 2 fetches, 1 list, 1 search");
    expect(explorationLabel([e("read", "pending")])).toBe("Exploring: 1 read");
  });
});
