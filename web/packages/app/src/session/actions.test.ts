import { describe, expect, it, vi } from "vitest";
import { createSessionActions, lastUserMessage, renameProblem } from "./actions";
import type { BelluClient } from "../events/provider";

const msg = (id: string, role: string, seq: number) => ({ id, role, seq, session_id: "s", time_created: 1 });

describe("session actions", () => {
  it("rejects empty and over-long titles", () => {
    expect(renameProblem("  ")).not.toBeNull();
    expect(renameProblem("a".repeat(257))).not.toBeNull();
    expect(renameProblem("ok")).toBeNull();
  });
  it("finds the newest user message", () => {
    expect(lastUserMessage([msg("a", "user", 1), msg("b", "assistant", 2), msg("c", "user", 3), msg("d", "assistant", 4)])?.id).toBe("c");
    expect(lastUserMessage([msg("b", "assistant", 2)])).toBeUndefined();
  });
  it("sends trimmed titles and does not call the server for invalid ones", async () => {
    const update = vi.fn().mockResolvedValue({});
    const a = createSessionActions({ session: { update } } as unknown as BelluClient);
    await a.rename("s", " New ");
    expect(update).toHaveBeenCalledWith("s", { title: "New" });
    await expect(a.rename("s", "")).rejects.toThrow();
    expect(update).toHaveBeenCalledTimes(1);
  });
  it("forks with or without a message id and reverts to a message", async () => {
    const fork = vi.fn().mockResolvedValue({});
    const revert = vi.fn().mockResolvedValue({});
    const a = createSessionActions({ session: { fork, revert } } as unknown as BelluClient);
    await a.fork("s");
    await a.fork("s", "m");
    await a.revert("s", "m");
    expect(fork).toHaveBeenNthCalledWith(1, "s", {});
    expect(fork).toHaveBeenNthCalledWith(2, "s", { message_id: "m" });
    expect(revert).toHaveBeenCalledWith("s", { message_id: "m" });
  });
});
