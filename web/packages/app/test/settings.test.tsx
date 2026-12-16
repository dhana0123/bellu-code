import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { McpPage } from "../src/settings/mcp";
import { ProvidersPage } from "../src/settings/providers";
import { parsePage, SETTINGS_PAGES, SettingsShell } from "../src/settings/shell";
import { SkillsPage } from "../src/settings/skills";
import type { SettingsApi } from "../src/settings/api";

afterEach(cleanup);
const api = (parts: Record<string, unknown>) => parts as unknown as SettingsApi;

describe("settings shell", () => {
  it("lists every section in order and defaults unknown pages to general", () => {
    expect(SETTINGS_PAGES.map((p) => p.id)).toEqual(["general", "providers", "mcp", "skills"]);
    expect(parsePage("nope")).toBe("general");
    expect(parsePage("skills")).toBe("skills");
  });

  it("renders the navigation without an error state", () => {
    render(() => (
      <Router>
        <Route path="/" component={() => <SettingsShell page="skills" api={api({ skill: { list: async () => ({ skills: [], warnings: [] }) } })} />} />
      </Router>
    ));
    expect(document.querySelectorAll("[data-settings-page]").length).toBe(4);
    expect(document.querySelector("[data-page='skills']")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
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
    fireEvent.click(screen.getByText("Remove"));
    await waitFor(() => expect(del).toHaveBeenCalledWith("p1"));
  });
});
