import { cleanup, render, waitFor } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { BelluClient } from "../events/provider";
import { createComposerStatus } from "./use-composer-status";

afterEach(cleanup);

function setup(status: (id: string) => Promise<unknown>) {
  let emit: (e: { type: string; data?: unknown }) => void = () => {};
  const events = { listen: (l: typeof emit) => ((emit = l), () => {}) };
  const client = { composer: { status } } as unknown as BelluClient;
  const [dir, setDir] = createSignal<string | undefined>("/a");
  const items = createComposerStatus(client, events, () => "s1", dir);
  return { items, emit: (e: { type: string; data?: unknown }) => emit(e), setDir };
}

function mount(status: (id: string) => Promise<unknown>) {
  let api!: ReturnType<typeof setup>;
  const { container } = render(() => {
    api = setup(status);
    return (
      <div>
        {api.items().map((i) => (
          <span>{i.text}</span>
        ))}
      </div>
    );
  });
  return { api, container };
}

describe("createComposerStatus", () => {
  it("reloads on session.idle for its own session and when the folder changes", async () => {
    const status = vi.fn(async () => ({ items: [{ id: "x", plugin: "p", severity: "info", text: "ok" }] }));
    const { api } = mount(status);
    await waitFor(() => expect(status).toHaveBeenCalledTimes(1));
    api.emit({ type: "session.idle", data: { session_id: "other" } });
    api.emit({ type: "step.ended", data: { session_id: "s1" } });
    expect(status).toHaveBeenCalledTimes(1);
    api.emit({ type: "session.idle", data: { session_id: "s1" } });
    await waitFor(() => expect(status).toHaveBeenCalledTimes(2));
    api.setDir("/b");
    await waitFor(() => expect(status).toHaveBeenCalledTimes(3));
    expect(status).toHaveBeenLastCalledWith("s1");
  });

  it("renders item text literally, never as markup", async () => {
    const { container } = mount(async () => ({ items: [{ id: "x", plugin: "p", severity: "info", text: "<b>x</b>" }] }));
    await waitFor(() => expect(container.textContent).toBe("<b>x</b>"));
    expect(container.querySelector("b")).toBeNull();
  });

  it("renders nothing when the call fails or the client has no composer method", async () => {
    const failing = mount(async () => {
      throw new Error("boom");
    });
    await Promise.resolve();
    expect(failing.container.textContent).toBe("");
    cleanup();
    const missing = render(() => {
      const items = createComposerStatus({} as BelluClient, { listen: () => () => {} }, () => "s1", () => undefined);
      return <div>{items().length}</div>;
    });
    await Promise.resolve();
    expect(missing.container.textContent).toBe("0");
  });
});
