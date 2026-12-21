import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { ThemeProvider, Toaster } from "@bellucode/ui";
import { GeneralPage } from "../src/settings/general";
import { afterEach, describe, expect, it, vi } from "vitest";
import { McpPage } from "../src/settings/mcp";
import { ProvidersPage } from "../src/settings/providers";
import { filterPages, parsePage, SETTINGS_PAGES, SettingsNav, SettingsShell } from "../src/settings/shell";
import { AppearancePage } from "../src/settings/appearance";
import { ModelsPage } from "../src/settings/models";
import { SkillsPage } from "../src/settings/skills";
import { ApprovalsPage } from "../src/settings/approvals";
import type { SettingsApi } from "../src/settings/api";

window.scrollTo = () => {}; // jsdom does not implement it; the Dialog scroll lock calls it
afterEach(cleanup);
const api = (parts: Record<string, unknown>) => parts as unknown as SettingsApi;

describe("settings shell", () => {
  it("lists every section in order, finds pages by keyword and defaults unknown pages to general", () => {
    expect(SETTINGS_PAGES.map((p) => p.id)).toEqual(["general", "appearance", "models", "providers", "knowledge-graph", "projects", "mcp", "plugins", "skills", "approvals"]);
    expect(parsePage("nope")).toBe("general");
    expect(parsePage("skills")).toBe("skills");
    expect(filterPages("theme").map((p) => p.id)).toEqual(["appearance"]);
    expect(filterPages("api key").map((p) => p.id)).toEqual(["providers"]);
  });
  it("shows the navigation with the current page and filters it by search", async () => {
    window.history.pushState({}, "", "/settings/skills");
    render(() => (
      <Router>
        <Route path="/settings/:page" component={() => <><SettingsNav /><SettingsShell api={api({ skill: { list: async () => ({ skills: [], warnings: [] }) } })} /></>} />
      </Router>
    ));
    await waitFor(() => expect(document.querySelector("[data-page='skills']")).toBeTruthy());
    expect(document.querySelectorAll("[data-settings-page]").length).toBe(SETTINGS_PAGES.length);
    expect(document.querySelector("[data-settings-page='skills']")?.getAttribute("aria-current")).toBe("page");
    fireEvent.input(screen.getByLabelText("Search settings"), { target: { value: "dark" } });
    expect([...document.querySelectorAll("[data-settings-page]")].map((e) => e.getAttribute("data-settings-page"))).toEqual(["appearance"]);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

const CONFIG = { model: "a/m1", default_agent: "build", compaction: { auto: true }, snapshot: { enabled: true } };
const lists = {
  model: { list: async () => ({ data: [{ provider_id: "a", model_id: "m1", name: "Model One" }, { provider_id: "a", model_id: "m2", name: "Model Two" }] }) },
  provider: { list: async () => ({ data: [{ id: "a", name: "Prov A", has_credentials: true, usable: true }] }) },
  agent: { list: async () => ({ data: [{ name: "build", mode: "primary", hidden: false, builtin: true }, { name: "explore", mode: "subagent", hidden: false, builtin: true, description: "Searches" }] }) },
};

describe("GeneralPage", () => {
  const renderGeneral = (update: (body: unknown) => Promise<unknown>) =>
    render(() => (
      <>
        <Toaster />
        <GeneralPage api={api({ config: { get: async () => CONFIG, update }, ...lists })} />
      </>
    ));
  it("saves a toggle at once with a merge patch", async () => {
    const update = vi.fn(async (b: unknown) => ({ ...CONFIG, ...(b as object) }));
    renderGeneral(update);
    const sw = await waitFor(() => screen.getByRole("switch", { name: "Automatic compaction" }));
    expect(sw.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(sw);
    await waitFor(() => expect(update).toHaveBeenCalledWith({ compaction: { auto: false } }));
    expect(screen.getByRole("switch", { name: "Codemode" }).getAttribute("aria-checked")).toBe("true");
    expect(screen.getByLabelText("Default model").textContent).toContain("Model One");
  });
  it("shows an error toast and the old value when saving fails", async () => {
    const update = vi.fn().mockRejectedValue(new Error("disk full"));
    renderGeneral(update);
    const sw = await waitFor(() => screen.getByRole("switch", { name: "Change tracking" }));
    fireEvent.click(sw);
    await waitFor(() => expect(screen.getByText("disk full")).toBeTruthy());
    await waitFor(() => expect(screen.getByRole("switch", { name: "Change tracking" }).getAttribute("aria-checked")).toBe("true"));
  });
});

describe("AppearancePage", () => {
  it("switches the theme preference", () => {
    render(() => (
      <ThemeProvider>
        <AppearancePage />
      </ThemeProvider>
    ));
    fireEvent.click(document.querySelector("[data-theme-choice='dark']")!);
    expect(document.querySelector("[data-theme-choice='dark']")?.getAttribute("aria-pressed")).toBe("true");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });
});

describe("ModelsPage", () => {
  it("lists models with switches, keeps disabled ones and hides a model through the config", async () => {
    const cfg = { providers: { a: { models: { old: { disabled: true } } } } };
    const update = vi.fn(async () => cfg);
    render(() => <ModelsPage api={api({ config: { get: async () => cfg, update }, ...lists })} />);
    await waitFor(() => expect(document.querySelector("[data-model-row='a/m1']")).toBeTruthy());
    expect(document.querySelector("[data-model-row='a/old'] [role='switch']")?.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(screen.getByRole("switch", { name: "Show Model Two" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith({ providers: { a: { models: { m2: { disabled: true } } } } }));
    expect(screen.getByRole("switch", { name: "Show Model Two" }).getAttribute("aria-checked")).toBe("false");
    fireEvent.input(screen.getByLabelText("Search models"), { target: { value: "one" } });
    expect(document.querySelectorAll("[data-model-row]").length).toBe(1);
    expect(screen.getByText("Explore subagent model")).toBeTruthy();
  });
});

describe("SkillsPage", () => {
  it("shows skills and their warnings", async () => {
    render(() => (
      <SkillsPage
        api={api({
          skill: {
            list: async () => ({
              skills: [{ name: "deploy", description: "Ship it" }],
              warnings: [{ path: "skills/bad/SKILL.md", message: "missing description" }],
            }),
          },
        })}
      />
    ));
    await waitFor(() => expect(screen.getByText("Ship it")).toBeTruthy());
    expect(document.querySelector("[data-skill='deploy']")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("missing description");
  });

  it("shows no warnings or error for a clean list", async () => {
    render(() => <SkillsPage api={api({ skill: { list: async () => ({ skills: [{ name: "a", description: "d" }], warnings: [] }) } })} />);
    await waitFor(() => expect(document.querySelector("[data-skill='a']")).toBeTruthy());
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("McpPage", () => {
  it("shows a failed server status with its error", async () => {
    render(() => (
      <McpPage
        api={api({
          mcp: {
            list: async () => ({
              data: [
                { name: "good", status: "connected" },
                { name: "bad", status: "failed", error: "spawn ENOENT" },
              ],
            }),
          },
        })}
      />
    ));
    await waitFor(() => expect(document.querySelector("[data-mcp='bad']")).toBeTruthy());
    expect(document.querySelector("[data-mcp='bad']")?.getAttribute("data-status")).toBe("failed");
    expect(screen.getByRole("alert").textContent).toBe("spawn ENOENT");
    expect(document.querySelector("[data-mcp='good'] [data-slot='mcp-error']")).toBeNull();
  });
});

describe("ProvidersPage", () => {
  it("reflects has_credentials and removes a credential", async () => {
    const del = vi.fn(async () => {});
    render(() => (
      <ProvidersPage
        api={api({
          provider: { list: async () => ({ data: [{ id: "p1", name: "P1", has_credentials: true }, { id: "p2", name: "P2", has_credentials: false }] }) },
          credential: { set: async () => {}, delete: del },
        })}
      />
    ));
    await waitFor(() => expect(document.querySelector("[data-provider='p1']")).toBeTruthy());
    expect(document.querySelector("[data-provider='p1'] [data-slot='credentials']")?.textContent).toBe("Credentials set");
    expect(document.querySelector("[data-provider='p2'] [data-slot='credentials']")?.textContent).toBe("No credentials");
    fireEvent.click(document.querySelector("[data-provider='p1'] button")!);
    fireEvent.click(await screen.findByText("Remove"));
    await waitFor(() => expect(del).toHaveBeenCalledWith("p1"));
  });
  it("sets a key from the dialog", async () => {
    const set = vi.fn(async () => {});
    render(() => (
      <ProvidersPage
        api={api({
          provider: { list: async () => ({ data: [{ id: "p2", name: "P2", has_credentials: false }] }) },
          credential: { set, delete: async () => {} },
        })}
      />
    ));
    await waitFor(() => expect(document.querySelector("[data-provider='p2']")).toBeTruthy());
    fireEvent.click(screen.getByText("Manage credentials"));
    const input = await screen.findByLabelText("API key for P2");
    expect(screen.queryByText("Remove")).toBeNull();
    fireEvent.input(input, { target: { value: "sk-1" } });
    fireEvent.click(screen.getByText("Set key"));
    await waitFor(() => expect(set).toHaveBeenCalledWith("p2", { type: "key", key: "sk-1" }));
  });
});

describe("saved approvals", () => {
  const rule = { id: "prl_1", project_id: "prj_1", tool: "shell", pattern: "git status *", time_created: 1, time_updated: 1 };
  it("lists rules and revokes one", async () => {
    let rules = [rule];
    const del = vi.fn(async () => {
      rules = [];
    });
    render(() => (
      <ApprovalsPage api={api({ permission: { rule: { list: async () => ({ data: rules }), delete: del, update: vi.fn() } } })} />
    ));
    await waitFor(() => expect(screen.getByText("git status *")).toBeTruthy());
    fireEvent.click(screen.getByText("Revoke"));
    await waitFor(() => expect(del).toHaveBeenCalledWith("prl_1"));
    await waitFor(() => expect(screen.getByText("No saved approvals yet.")).toBeTruthy());
  });
  it("edits a rule's pattern", async () => {
    const update = vi.fn(async () => ({ ...rule, pattern: "git *" }));
    render(() => (
      <ApprovalsPage api={api({ permission: { rule: { list: async () => ({ data: [rule] }), delete: vi.fn(), update } } })} />
    ));
    await waitFor(() => expect(screen.getByText("Edit")).toBeTruthy());
    fireEvent.click(screen.getByText("Edit"));
    fireEvent.input(screen.getByLabelText("Pattern for shell"), { target: { value: "git *" } });
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(update).toHaveBeenCalledWith("prl_1", { pattern: "git *" }));
  });
});
