import { createRoot } from "solid-js";
import { describe, expect, it, vi } from "vitest";
import { createSessionFeedback } from "./feedback";

function setup(over: { set?: () => Promise<unknown>; del?: () => Promise<unknown> } = {}) {
  const fb = {
    list: vi.fn(async () => ({ data: [{ message_id: "m1", session_id: "s", value: "bad", time_updated: 1 }] })),
    set: vi.fn(over.set ?? (async () => ({}))),
    delete: vi.fn(over.del ?? (async () => undefined)),
  };
  const client = { message: { feedback: fb } } as never;
  let api!: ReturnType<typeof createSessionFeedback>;
  const dispose = createRoot((d) => {
    api = createSessionFeedback(() => "s", client);
    return d;
  });
  return { api, fb, dispose };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("createSessionFeedback", () => {
  it("loads existing feedback", async () => {
    const { api, dispose } = setup();
    await tick();
    expect(api.value("m1")).toBe("bad");
    expect(api.value("m2")).toBeNull();
    dispose();
  });

  it("updates optimistically before the request resolves", async () => {
    let release!: () => void;
    const { api, fb, dispose } = setup({ set: () => new Promise((r) => (release = () => r({}))) });
    await tick();
    const p = api.set("m2", "good");
    expect(api.value("m2")).toBe("good");
    release();
    await p;
    expect(fb.set).toHaveBeenCalledWith("s", "m2", { value: "good" });
    expect(api.value("m2")).toBe("good");
    dispose();
  });

  it("rolls back a failed set to the previous value and reports the error", async () => {
    const { api, dispose } = setup({ set: async () => Promise.reject(new Error("boom")) });
    await tick();
    await api.set("m1", "good");
    expect(api.value("m1")).toBe("bad");
    expect(api.error()).toBeTruthy();
    dispose();
  });

  it("clear removes the value, and rolls back when the delete fails", async () => {
    const ok = setup();
    await tick();
    await ok.api.clear("m1");
    expect(ok.api.value("m1")).toBeNull();
    expect(ok.fb.delete).toHaveBeenCalledWith("s", "m1");
    ok.dispose();
    const bad = setup({ del: async () => Promise.reject(new Error("boom")) });
    await tick();
    await bad.api.clear("m1");
    expect(bad.api.value("m1")).toBe("bad");
    bad.dispose();
  });
});
