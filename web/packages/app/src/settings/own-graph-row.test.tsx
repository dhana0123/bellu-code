import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { OwnGraphApi } from "../setup/own-graph-logic";
import { OwnGraphRow } from "./own-graph-row";
const st = (configured: boolean, url = "") => ({ configured, url }) as never;
function make(initial: unknown) {
  return {
    get: vi.fn(async () => initial),
    test: vi.fn(async () => ({ ok: true })),
    save: vi.fn(async () => st(true, "https://g.example.com")),
    remove: vi.fn(async () => st(false)),
  } as unknown as OwnGraphApi & { remove: ReturnType<typeof vi.fn> };
}
describe("OwnGraphRow", () => {
  afterEach(cleanup);
  it("shows Not connected and Connect when none is configured", async () => {
    render(() => <OwnGraphRow api={make(st(false))} />);
    expect(await screen.findByText("Not connected")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Connect" })).toBeTruthy();
  });
  it("shows the URL and Change, opens the dialog with Remove, and updates after remove", async () => {
    const api = make(st(true, "https://mine.example.com"));
    render(() => <OwnGraphRow api={api} />);
    expect(await screen.findByText("https://mine.example.com")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
    await waitFor(() => expect(screen.getByText("Not connected")).toBeTruthy());
    expect(screen.getByRole("button", { name: "Connect" })).toBeTruthy();
  });
});
