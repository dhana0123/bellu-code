import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { BelluDesktop } from "../desktop";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { FolderBrowser } from "./folder-browser";

afterEach(() => {
  cleanup();
  delete (globalThis as { belluDesktop?: BelluDesktop }).belluDesktop;
});

function client() {
  const dirs = vi.fn(async (q?: { path: string }) => ({ path: q?.path ?? "/home/u", parent: "/home", truncated: false, dirs: [] }));
  return { c: { subscribe: () => () => {}, fs: { dirs } } as unknown as BelluClient, dirs };
}

function mount(c: BelluClient) {
  const onChange = vi.fn();
  render(() => (
    <AppEventsProvider client={c}>
      <FolderBrowser onChange={onChange} />
    </AppEventsProvider>
  ));
  return onChange;
}

const browse = () => document.querySelector("[data-slot='browse']") as HTMLButtonElement | null;

describe("FolderBrowser native picker", () => {
  it("has no Browse button in a browser", async () => {
    const { c, dirs } = client();
    mount(c);
    await waitFor(() => expect(dirs).toHaveBeenCalled());
    expect(browse()).toBeNull();
  });

  it("lists the folder chosen in the desktop app's native dialog", async () => {
    const openDirectory = vi.fn(async () => "/work/repo");
    (globalThis as { belluDesktop?: Partial<BelluDesktop> }).belluDesktop = { platform: "linux", openDirectory };
    const { c, dirs } = client();
    const onChange = mount(c);
    fireEvent.click(await screen.findByText("Browse…"));
    await waitFor(() => expect(dirs).toHaveBeenCalledWith({ path: "/work/repo" }));
    await waitFor(() => expect(onChange).toHaveBeenLastCalledWith("/work/repo"));
  });

  it("keeps the listing when the dialog is cancelled", async () => {
    (globalThis as { belluDesktop?: Partial<BelluDesktop> }).belluDesktop = { platform: "linux", openDirectory: async () => null };
    const { c, dirs } = client();
    mount(c);
    await waitFor(() => expect(dirs).toHaveBeenCalledTimes(1));
    fireEvent.click(await screen.findByText("Browse…"));
    await new Promise((r) => setTimeout(r, 20));
    expect(dirs).toHaveBeenCalledTimes(1);
  });
});
