import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { ThemeProvider, Toaster } from "@bellucode/ui";
import { GeneralPage } from "../src/settings/general";
import { afterEach, describe, expect, it, vi } from "vitest";
import { McpPage } from "../src/settings/mcp";
import { ProvidersPage } from "../src/settings/providers";
import { parsePage, SETTINGS_PAGES, SettingsShell } from "../src/settings/shell";
import { SkillsPage } from "../src/settings/skills";
import { ApprovalsPage } from "../src/settings/approvals";
import type { SettingsApi } from "../src/settings/api";

window.scrollTo = () => {}; // jsdom does not implement it; the Dialog scroll lock calls it
afterEach(cleanup);
const api = (parts: Record<string, unknown>) => parts as unknown as SettingsApi;

describe("settings shell", () => {
  it("lists every section in order and defaults unknown pages to general", () => {
    expect(SETTINGS_PAGES.map((p) => p.id)).toEqual(["general", "providers", "mcp", "plugins", "skills", "approvals"]);
    expect(parsePage("nope")).toBe("general");
    expect(parsePage("skills")).toBe("skills");
  });

  it("renders the navigation without an error state", () => {
    render(() => (
      <Router>
        <Route path="/" component={() => <SettingsShell page="skills" api={api({ skill: { list: async () => ({ skills: [], warnings: [] }) } })} />} />
      </Router>
    ));
    expect(document.querySelectorAll("[data-settings-page]").length).toBe(SETTINGS_PAGES.length);
    expect(document.querySelector("[role='tablist']")?.getAttribute("aria-orientation")).toBe("vertical");
    expect(document.querySelector("[data-page='skills']")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("GeneralPage", () => {
  const renderGeneral = (update: () => Promise<unknown>) =>
    render(() => (
      <ThemeProvider>
        <Toaster />
        <GeneralPage api={api({ config: { get: async () => ({ model: "m", default_agent: "a" }), update } })} />
      </ThemeProvider>
    ));
  it("switches the theme preference", () => {
    renderGeneral(async () => {});
    fireEvent.click(document.querySelector("[data-theme-choice='dark']")!);
    expect(document.querySelector("[data-theme-choice='dark']")?.getAttribute("aria-pressed")).toBe("true");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });
  it("shows a success toast on save and an error toast with the message on failure", async () => {
    const update = vi.fn().mockResolvedValueOnce({}).mockRejectedValueOnce(new Error("disk full"));
    renderGeneral(update);
    await waitFor(() => expect((screen.getByLabelText("Default model") as HTMLInputElement).value).toBe("m"));
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(screen.getByText("Settings saved")).toBeTruthy());
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(screen.getByText("disk full")).toBeTruthy());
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
