import { MemoryRouter, Route, createMemoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { buildItems, filterItems, groupItems, parseTab, skillFileName, skillScope } from "./model";
import { CustomizePage, type CustomizeApi } from "./page";

afterEach(cleanup);
// The dialog scrolls the page when it opens; jsdom has no scrolling.
window.scrollTo = (() => {}) as typeof window.scrollTo;

const skill = (name: string, source: string, over = {}) => ({ name, description: `${name} desc`, source, enabled: true, path: `/p/${name}/SKILL.md`, content: "body", ...over });

describe("customize model", () => {
  it("maps skill sources to scopes and warnings to error rows", () => {
    expect(skillScope({ source: "global" })).toBe("User");
    expect(skillScope({ source: "plugin", plugin: "figma" })).toBe("Plugin · figma");
    expect(skillFileName("/a/.claude/skills/sales/SKILL.md")).toBe("sales");
    expect(skillFileName("/a/skills/loose.md")).toBe("loose");
    const items = buildItems({ skills: { skills: [skill("a", "global")], warnings: [{ path: "/x/sales/SKILL.md", message: "bad yaml" }] } });
    expect(items.map((i) => [i.name, i.scope, i.error])).toEqual([
      ["a", "User", undefined],
      ["sales", "Needs attention", "Error parsing skill: bad yaml"],
    ]);
  });
  it("joins MCP config with live status and keeps skill/mcp commands out of Commands", () => {
    const items = buildItems({
      mcp: [{ name: "db", status: "failed", error: "boom", tools: 0, auth: "none" }],
      mcpConfig: { db: {}, off: { enabled: false } },
      commands: [
        { name: "review", source: "builtin" },
        { name: "deploy", source: "skill" },
        { name: "db:q", source: "mcp" },
      ],
    });
    expect(items.filter((i) => i.kind === "mcp").map((i) => [i.name, i.status, i.error, i.enabled])).toEqual([
      ["db", "failed", "boom", true],
      ["off", "disabled", undefined, false],
    ]);
    expect(items.filter((i) => i.kind === "commands").map((i) => i.name)).toEqual(["/review"]);
  });
  it("filters by tab and query and groups by kind then scope", () => {
    const items = buildItems({ skills: { skills: [skill("b", "project"), skill("a", "global"), skill("c", "builtin")], warnings: [] }, instructions: ["docs/rules.md"] });
    expect(filterItems(items, "skills", "B DESC").map((i) => i.name)).toEqual(["b"]);
    expect(groupItems(filterItems(items, "skills", ""), "skills").map((g) => g.title)).toEqual(["Project", "User", "Built-in"]);
    expect(groupItems(items, "all").map((g) => g.title)).toEqual(["Skills · Project", "Skills · User", "Skills · Built-in", "Rules · Config"]);
    expect(parseTab("mcp")).toBe("mcp");
    expect(parseTab("nope")).toBe("all");
  });
});

function api(over: Partial<{ [K in keyof CustomizeApi]: Partial<CustomizeApi[K]> }> = {}) {
  const base = {
    config: { get: vi.fn(async () => ({ mcp: { db: { type: "local" } } })), update: vi.fn(async () => ({})) },
    skill: {
      list: vi.fn(async () => ({ skills: [skill("alpha", "global")], warnings: [{ path: "/h/.claude/skills/sales/SKILL.md", message: "x" }] })),
      update: vi.fn(async () => ({})),
      create: vi.fn(async (b: { name: string }) => skill(b.name, "global")),
    },
    mcp: {
      list: vi.fn(async () => ({ data: [{ name: "db", status: "connected", tools: 3, auth: "none" }] })),
      create: vi.fn(async () => ({})),
      delete: vi.fn(async () => ({})),
      connect: vi.fn(async () => ({})),
      disconnect: vi.fn(async () => ({})),
      auth: { start: vi.fn(async () => ({ url: "https://x" })) },
    },
    plugin: { list: vi.fn(async () => ({ data: [] })) },
    agent: { list: vi.fn(async () => ({ data: [{ name: "explore", builtin: true, hidden: false, mode: "subagent" }] })) },
    command: { list: vi.fn(async () => ({ data: [] })) },
  };
  for (const [k, v] of Object.entries(over)) Object.assign((base as Record<string, object>)[k]!, v);
  return base as unknown as CustomizeApi & typeof base;
}
function mount(a: CustomizeApi, url = "/customize") {
  const history = createMemoryHistory();
  history.set({ value: url });
  const view = render(() => (
    <MemoryRouter history={history}>
      <Route path="/customize" component={() => <CustomizePage api={a} />} />
      <Route path="/" component={() => <p data-home>home</p>} />
    </MemoryRouter>
  ));
  return Object.assign(view, { history });
}

describe("CustomizePage", () => {
  it("opens on the tab from the URL and shows skills with their errors", async () => {
    mount(api(), "/customize?tab=skills");
    await screen.findByText("alpha");
    expect(document.querySelector('[data-tab="skills"]')?.getAttribute("aria-selected")).toBe("true");
    expect(document.querySelector("[data-item-error]")?.textContent).toBe("Error parsing skill: x");
    expect(screen.queryByText("db")).toBeNull();
    expect(document.querySelector('[data-group="User"]')).not.toBeNull();
  });
  it("switches a skill off through skill.update", async () => {
    const a = api();
    mount(a, "/customize?tab=skills");
    fireEvent.click(await screen.findByRole("switch", { name: "Enable alpha" }));
    await waitFor(() => expect(a.skill.update).toHaveBeenCalledWith("alpha", { enabled: false }));
  });
  it("filters with search across all kinds", async () => {
    mount(api());
    await screen.findByText("alpha");
    expect(screen.getByText("db")).toBeTruthy();
    fireEvent.input(screen.getByLabelText("Search plugins, skills and MCPs"), { target: { value: "explore" } });
    await waitFor(() => expect(screen.queryByText("alpha")).toBeNull());
    expect(screen.getByText("explore")).toBeTruthy();
  });
  it("adds an MCP server from the New dialog", async () => {
    const a = api();
    mount(a, "/customize?tab=mcp");
    await screen.findByText("db");
    fireEvent.click(document.querySelector('[data-new="mcp"]')!);
    fireEvent.input(await screen.findByLabelText("Name"), { target: { value: "files" } });
    fireEvent.input(screen.getByLabelText("Command"), { target: { value: "npx srv" } });
    fireEvent.click(screen.getByText("Add server"));
    await waitFor(() => expect(a.mcp.create).toHaveBeenCalledWith({ name: "files", server: { type: "local", command: ["npx", "srv"] } }));
    // The list reloads and the dialog closes before the test ends.
    await waitFor(() => expect(a.mcp.list).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText("Add server")).toBeNull());
  });
  it("creates a skill from the New dialog", async () => {
    const a = api();
    mount(a, "/customize?tab=skills");
    await screen.findByText("alpha");
    fireEvent.click(document.querySelector('[data-new="skills"]')!);
    fireEvent.input(await screen.findByLabelText("Skill name"), { target: { value: "bad name" } });
    fireEvent.click(screen.getByText("Create skill"));
    expect((await screen.findByRole("alert")).textContent).toContain("letters, digits");
    fireEvent.input(screen.getByLabelText("Skill name"), { target: { value: "test" } });
    fireEvent.click(screen.getByRole("radio", { name: /Project/ }));
    fireEvent.click(screen.getByText("Create skill"));
    await waitFor(() => expect(a.skill.create).toHaveBeenCalledWith({ name: "test", scope: "project" }));
    await waitFor(() => expect(screen.queryByText("Create skill")).toBeNull());
  });
  it("Create with Bellu Code opens a new chat with the skill setup prompt", async () => {
    const view = mount(api(), "/customize?tab=skills");
    await screen.findByText("alpha");
    fireEvent.click(document.querySelector('[data-new-agent="skills"]')!);
    await screen.findByText("home");
    const url = new URL(view.history.get(), "http://x");
    expect(url.pathname).toBe("/");
    expect(url.searchParams.get("prompt")).toContain("Help me create a new Bellu Code skill");
  });
  it("offers Create with Bellu Code on an empty tab", async () => {
    mount(api({ agent: { list: vi.fn(async () => ({ data: [] })) } }), "/customize?tab=subagents");
    await waitFor(() => expect(document.querySelector('[data-new-agent="subagents"]')).not.toBeNull());
    expect(document.querySelector('[data-new="subagents"]')).toBeNull();
  });
  it("keeps the other sources when one fails", async () => {
    mount(api({ plugin: { list: vi.fn(async () => Promise.reject(new Error("down"))) } }));
    await screen.findByText("alpha");
    expect(screen.getByRole("alert").textContent).toContain("Could not load plugins");
  });
});
