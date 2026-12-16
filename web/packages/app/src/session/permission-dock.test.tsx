import { describe, expect, it } from "vitest";
import { requestsForSession } from "./permission-dock";

describe("requestsForSession", () => {
  it("keeps only the requests of the session", () => {
    const all = {
      a: { id: "a", session_id: "s1", tool: "shell", target: "ls" },
      b: { id: "b", session_id: "s2", tool: "edit", target: "x" },
    };
    expect(requestsForSession(all, "s1").map((p) => p.id)).toEqual(["a"]);
  });
});
