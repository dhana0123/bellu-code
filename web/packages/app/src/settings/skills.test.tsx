import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SettingsApi } from "./api";
import { SkillsPage } from "./skills";

const info = (name: string, enabled = true) => ({ name, description: `${name} desc`, enabled, source: "project", path: "/p", content: "" });
function make(over: Partial<SettingsApi["skill"]> = {}) {
  const skill = {
    list: vi.fn(async () => ({ skills: [info("alpha")], warnings: null })),
    update: vi.fn(async (name: string, b: { enabled: boolean }) => info(name, b.enabled)),
    index: vi.fn(async () => ({ data: [{ name: "beta", description: "b", version: "1", installed: false }] })),
    install: vi.fn(async () => info("beta")),
    ...over,
  };
  return { skill, api: { skill } as unknown as SettingsApi };
}

describe("SkillsPage", () => {
  afterEach(cleanup);
  it("shows the source badge and name", async () => {
    render(() => <SkillsPage api={make().api} />);
    await screen.findByText("alpha");
    const card = document.querySelector('[data-skill="alpha"]')!;
    expect(card.querySelector('[data-slot="source"]')?.textContent).toBe("project");
  });

  it("rolls back the switch and alerts when update fails", async () => {
    const { api } = make({ update: vi.fn(async () => Promise.reject(new Error("nope"))) as never });
    render(() => <SkillsPage api={api} />);
    const sw = await screen.findByRole("switch", { name: "Enable alpha" });
    fireEvent.click(sw);
    await waitFor(() => expect(document.querySelector('[data-slot="skills-alert"]')).toBeTruthy());
    expect(sw.getAttribute("aria-checked")).toBe("true");
  });

  it("opens Find more skills in a new tab with noopener noreferrer", async () => {
    render(() => <SkillsPage api={make().api} indexUrl="https://skills.example/index" />);
    const link = await screen.findByText("Find more skills");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
  });

  it("disables the install button and sets aria-busy while installing", async () => {
    let release!: () => void;
    const { api, skill } = make({ install: vi.fn(() => new Promise((r) => (release = () => r(info("beta"))))) as never });
    render(() => <SkillsPage api={api} indexUrl="https://skills.example/index" />);
    const btn = await screen.findByRole("button", { name: "Install beta" });
    fireEvent.click(btn);
    await waitFor(() => expect(btn.getAttribute("aria-busy")).toBe("true"));
    expect((btn as HTMLButtonElement).disabled).toBe(true);
    expect(skill.install).toHaveBeenCalledWith({ name: "beta", url: "https://skills.example/index" });
    release();
    await waitFor(() => expect(btn.getAttribute("aria-busy")).toBe("false"));
  });
});
