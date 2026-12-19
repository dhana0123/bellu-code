import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ScannersPage } from "../src/scanners/page";
import { ENGINES } from "../src/scanners/store";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

function mount() {
  const api = {
    scanners: async () => ({ items: [] }),
    roots: async () => ({ items: [{ path: "/home/u/code/shop", status: "completed", engines: [] }, { path: "/home/u/code/api", status: "completed", engines: [] }] }),
    startProject: vi.fn(async () => ({})),
  };
  render(() => <ScannersPage api={api as never} listen={() => () => {}} />);
  return api;
}
const box = () => screen.getByRole("checkbox", { name: "Select all scanners" });

describe("Scanners page", () => {
  it("shows the project switcher top left and every scanner type", async () => {
    mount();
    const trigger = await screen.findByLabelText("/home/u/code/shop, project");
    expect(trigger.textContent).toContain("shop");
    await waitFor(() => expect(document.querySelectorAll("[data-engine]")).toHaveLength(ENGINES.length));
  });
  it("selects and clears all scanner types", async () => {
    const api = mount();
    await waitFor(() => expect(document.querySelectorAll("[data-engine]")).toHaveLength(ENGINES.length));
    expect(box().getAttribute("aria-checked")).toBe("mixed");
    fireEvent.click(box());
    await waitFor(() => expect(box().getAttribute("aria-checked")).toBe("true"));
    expect(document.querySelectorAll('[data-engine][aria-pressed="true"]')).toHaveLength(ENGINES.length);
    fireEvent.click(box());
    await waitFor(() => expect(box().getAttribute("aria-checked")).toBe("false"));
    expect((screen.getByText("Start scan").closest("button") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByLabelText("Include Secrets"));
    fireEvent.click(screen.getByText("Start scan"));
    await waitFor(() => expect(api.startProject).toHaveBeenCalledWith(expect.objectContaining({ directory: "/home/u/code/shop", engines: ["secrets"] })));
  });
});
