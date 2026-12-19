import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { UsageWarning } from "./usage-warning";
afterEach(cleanup);
function mount(used: number, limit: number) {
  const compact = vi.fn(async () => ({}));
  const client = {
    subscribe: () => () => {},
    session: { context: async () => ({ used, limit, parts: [], measured: true, model: "m" }), compact },
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <UsageWarning sessionId="s" />
    </AppEventsProvider>
  ));
  return { compact };
}
describe("UsageWarning", () => {
  it("shows a status with the percentage above the threshold", async () => {
    mount(900, 1000);
    const tray = await screen.findByRole("status");
    expect(tray.textContent).toContain("90%");
    expect(screen.getByRole("button", { name: "Compact" })).toBeTruthy();
  });
  it("stays hidden below the threshold and when the limit is 0", async () => {
    mount(100, 1000);
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 10));
    expect(screen.queryByRole("status")).toBeNull();
    cleanup();
    mount(900, 0);
    await new Promise((r) => setTimeout(r, 10));
    expect(screen.queryByRole("status")).toBeNull();
  });
  it("calls session.compact and hides afterwards", async () => {
    const { compact } = mount(900, 1000);
    fireEvent.click(await screen.findByRole("button", { name: "Compact" }));
    await waitFor(() => expect(compact).toHaveBeenCalledWith("s", {}));
    await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  });
  it("hides on dismiss", async () => {
    mount(900, 1000);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  });
});
