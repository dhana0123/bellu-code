import { describe, expect, it, vi } from "vitest";
import type { BelluClient } from "../events/provider";
import { worktreeBranch } from "./logic/branch";
import { localSelection, type Selection } from "./logic/selection";
import { startSession } from "./start";

function fake(over: { worktreeCreate?: () => Promise<unknown>; directory?: () => Promise<unknown> } = {}) {
  const calls: string[] = [];
  const create = vi.fn(async () => (calls.push("session.create"), { id: "ses_ABCDEFGH1234" }));
  const worktreeCreate = vi.fn<(...args: unknown[]) => Promise<unknown>>(async () => (calls.push("worktree.create"), over.worktreeCreate?.() ?? {}));
  const directory = vi.fn<(...args: unknown[]) => Promise<unknown>>(async () => (calls.push("session.directory"), over.directory?.() ?? {}));
  const client = { session: { create, directory }, worktree: { create: worktreeCreate } } as unknown as BelluClient;
  const send = vi.fn<(id: string) => Promise<void>>(async () => void calls.push("send"));
  return { client, create, worktreeCreate, directory, send, calls };
}

describe("startSession", () => {
  it("creates the session in the project and sends for a local repository", async () => {
    const f = fake();
    const result = await startSession(f.client, localSelection("prj_a"), f.send);
    expect(f.create).toHaveBeenCalledWith({ project_id: "prj_a" });
    expect(f.worktreeCreate).not.toHaveBeenCalled();
    expect(f.directory).not.toHaveBeenCalled();
    expect(f.send).toHaveBeenCalledWith("ses_ABCDEFGH1234");
    expect(result).toEqual({ session: { id: "ses_ABCDEFGH1234" } });
  });

  it("creates a worktree with a generated branch before sending", async () => {
    const f = fake();
    const sel: Selection = { location: "local", projectId: "prj_a", target: { kind: "new-worktree" } };
    const result = await startSession(f.client, sel, f.send);
    const branch = worktreeBranch("ses_ABCDEFGH1234");
    expect(branch).toMatch(/^bellu\/[a-z0-9-]+$/);
    expect(f.worktreeCreate).toHaveBeenCalledWith({ branch, session_id: "ses_ABCDEFGH1234", project_id: "prj_a" });
    expect(f.calls).toEqual(["session.create", "worktree.create", "send"]);
    expect(result.error).toBeUndefined();
  });

  it("points the session at an existing worktree before sending", async () => {
    const f = fake();
    const sel: Selection = { location: "local", projectId: "prj_a", target: { kind: "worktree", directory: "/w/feat" } };
    await startSession(f.client, sel, f.send);
    expect(f.directory).toHaveBeenCalledWith("ses_ABCDEFGH1234", { directory: "/w/feat" });
    expect(f.calls).toEqual(["session.create", "session.directory", "send"]);
  });

  it("keeps the session and reports the error when the worktree step fails, without sending", async () => {
    const boom = new Error("not a git repository");
    const f = fake({ worktreeCreate: () => Promise.reject(boom) });
    const sel: Selection = { location: "local", projectId: "prj_a", target: { kind: "new-worktree" } };
    const result = await startSession(f.client, sel, f.send);
    expect(result.session.id).toBe("ses_ABCDEFGH1234");
    expect(result.error).toBe(boom);
    expect(f.send).not.toHaveBeenCalled();
  });

  it("keeps the session when the existing-worktree directory call fails", async () => {
    const boom = new Error("gone");
    const f = fake({ directory: () => Promise.reject(boom) });
    const sel: Selection = { location: "local", projectId: "prj_a", target: { kind: "worktree", directory: "/w/x" } };
    const result = await startSession(f.client, sel, f.send);
    expect(result.error).toBe(boom);
    expect(f.send).not.toHaveBeenCalled();
  });

  it("rejects when the session cannot be created", async () => {
    const f = fake();
    f.create.mockRejectedValueOnce(new Error("down"));
    await expect(startSession(f.client, localSelection("prj_a"), f.send)).rejects.toThrow("down");
    expect(f.send).not.toHaveBeenCalled();
  });
});
