import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SettingsApi } from "./api";
import { GeneralPage } from "./general";

function make(config: Record<string, unknown> = {}) {
  const update = vi.fn(async (b: Record<string, unknown>) => ({ ...config, ...b }));
  const api = {
    config: { get: vi.fn(async () => config), update },
    model: { list: vi.fn(async () => ({ data: [] })) },
    provider: { list: vi.fn(async () => ({ data: [] })) },
    agent: { list: vi.fn(async () => ({ data: [] })) },
  } as unknown as SettingsApi;
  return { api, update };
}

describe("GeneralPage online vulnerability lookups", () => {
  afterEach(cleanup);
  it("is on when unset and states what is sent", async () => {
    render(() => <GeneralPage api={make().api} />);
    const sw = await screen.findByRole("switch", { name: "Online vulnerability lookups" });
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText(/Only package names, versions and ecosystems are sent; source code and file paths are never sent/)).toBeTruthy();
  });
  it("writes vuln.online_lookups false through config.update", async () => {
    const { api, update } = make();
    render(() => <GeneralPage api={api} />);
    fireEvent.click(await screen.findByRole("switch", { name: "Online vulnerability lookups" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith({ vuln: { online_lookups: false } }));
  });
  it("shows off when set to false", async () => {
    render(() => <GeneralPage api={make({ vuln: { online_lookups: false } }).api} />);
    const sw = await screen.findByRole("switch", { name: "Online vulnerability lookups" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
  });
});
