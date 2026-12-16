import { RequestError } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { describeSubmitError, groupModels, pickableAgents } from "./composer";

const agent = (name: string, over = {}) => ({ name, builtin: false, hidden: false, mode: "primary", ...over });

describe("composer helpers", () => {
  it("lists build and plan first and hides subagents", () => {
    const out = pickableAgents([agent("zed"), agent("plan"), agent("sub", { mode: "subagent" }), agent("build"), agent("h", { hidden: true })]);
    expect(out.map((a) => a.name)).toEqual(["build", "plan", "zed"]);
  });
  it("groups models by provider and drops providers without credentials", () => {
    const m = (provider_id: string, model_id: string) => ({ provider_id, model_id, name: model_id }) as never;
    const groups = groupModels([m("a", "x"), m("b", "y")], [
      { id: "a", name: "A", has_credentials: true },
      { id: "b", name: "B", has_credentials: false },
    ]);
    expect(groups.map((g) => g.provider.id)).toEqual(["a"]);
  });
  it("words a 409 conflict specifically", () => {
    const err = new RequestError("conflict", "session.prompt", 409, { error: { code: "conflict", message: "busy", retryable: false } } as never);
    expect(describeSubmitError(err)).toContain("already running");
  });
});
