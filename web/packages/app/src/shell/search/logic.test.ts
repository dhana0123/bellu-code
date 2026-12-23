import { describe, expect, it, vi } from "vitest";
import {
  buildResults,
  filterActions,
  FILE_ERROR_MESSAGE,
  flatten,
  moveActive,
  nextTab,
  NO_SESSION_MESSAGE,
  rankProjects,
  rankSessions,
  tabsFor,
  splitPath,
  type ActionItem,
  type ProjectItem,
  type SessionItem,
} from "./logic";

const s = (id: string, title: string, updated: number, project = "alpha"): SessionItem => ({ kind: "session", id, title, project, updated });
const a = (id: string, label: string, keywords: string[] = []): ActionItem => ({ kind: "action", id, label, keywords, run: vi.fn() });

const sessions = [s("1", "Bug repro and fix", 30), s("2", "Fix login", 10), s("3", "Agentic mode explanation", 20, "beta")];
const pr = (key: string, name: string, root: string, updated: number): ProjectItem => ({ kind: "project", key, name, root, updated });
const projects = [pr("a", "Alpha", "/w/alpha", 10), pr("b", "Beta", "/w/beta", 30), pr("c", "Gamma", "/w/gamma", 20)];
const actions = [a("back", "Go Back", ["previous", "history"]), a("settings", "Settings", ["preferences"])];
const keys = (g: { key: string }[]) => g.map((x) => x.key);

describe("rankSessions", () => {
  it("lists the newest sessions for a blank query", () => {
    expect(rankSessions(sessions, "  ", 2).map((x) => x.id)).toEqual(["1", "3"]);
  });
  it("matches every word in the title or project, ignoring case", () => {
    expect(rankSessions(sessions, "FIX bug", 10).map((x) => x.id)).toEqual(["1"]);
    expect(rankSessions(sessions, "beta", 10).map((x) => x.id)).toEqual(["3"]);
  });
  it("puts title-prefix matches first", () => {
    expect(rankSessions(sessions, "fix", 10).map((x) => x.id)).toEqual(["2", "1"]);
  });
});

describe("filterActions", () => {
  it("matches the label or a keyword", () => {
    expect(filterActions(actions, "history").map((x) => x.id)).toEqual(["back"]);
    expect(filterActions(actions, "sett").map((x) => x.id)).toEqual(["settings"]);
    expect(filterActions(actions, "")).toHaveLength(2);
  });
});

describe("rankProjects", () => {
  const ps = [pr("a", "Alpha", "/w/alpha", 10), pr("b", "Beta", "/w/beta", 30), pr("c", "Gamma alpha tools", "/w/g", 20)];
  it("lists the most recently used for a blank query", () => {
    expect(rankProjects(ps, "", 2).map((x) => x.key)).toEqual(["b", "c"]);
  });
  it("matches the name or folder and puts name-prefix matches first", () => {
    expect(rankProjects(ps, "alpha", 10).map((x) => x.key)).toEqual(["a", "c"]);
    expect(rankProjects(ps, "/w/beta", 10).map((x) => x.key)).toEqual(["b"]);
  });
});

describe("buildResults", () => {
  const files = { paths: ["src/a.ts", "src/b.ts"], loading: false, error: false };
  const base = { projects, sessions, actions };

  it("All with a blank query shows projects, sessions and actions, not files", () => {
    expect(keys(buildResults({ ...base, tab: "all", query: "", files }))).toEqual(["projects", "sessions", "actions"]);
  });
  it("All with a query inside a session adds files, in order", () => {
    const g = buildResults({ ...base, tab: "all", query: "a", files });
    expect(keys(g)).toEqual(["projects", "sessions", "files", "actions"]);
  });
  it("outside a session there is no Files group in All", () => {
    expect(keys(buildResults({ ...base, tab: "all", query: "a", files: null }))).not.toContain("files");
  });
  it("leaves out empty groups", () => {
    expect(buildResults({ ...base, tab: "all", query: "zzz", files: { paths: [], loading: false, error: false } })).toEqual([]);
  });
  it("a single-kind tab shows only its group", () => {
    expect(keys(buildResults({ ...base, tab: "projects", query: "", files }))).toEqual(["projects"]);
    expect(keys(buildResults({ ...base, tab: "sessions", query: "", files }))).toEqual(["sessions"]);
    expect(keys(buildResults({ ...base, tab: "files", query: "a", files }))).toEqual(["files"]);
  });
  it("a failed file search shows a message and keeps the other groups", () => {
    const g = buildResults({ ...base, tab: "all", query: "fix", files: { paths: ["x"], loading: false, error: true } });
    const f = g.find((x) => x.key === "files");
    expect(f?.message).toBe(FILE_ERROR_MESSAGE);
    expect(f?.items).toEqual([]);
    expect(keys(g)).toContain("sessions");
  });
  it("keeps the Files heading while the first request is pending", () => {
    const g = buildResults({ ...base, tab: "files", query: "a", files: { paths: [], loading: true, error: false } });
    expect(g[0]?.loading).toBe(true);
  });
  it("the Files tab without a session explains why", () => {
    const [g] = buildResults({ ...base, tab: "files", query: "a", files: null });
    expect(g?.message).toBe(NO_SESSION_MESSAGE);
  });
  it("caps the All tab at 8 rows a group", () => {
    const many = Array.from({ length: 20 }, (_, i) => s(String(i), `t${i}`, i));
    const g = buildResults({ ...base, sessions: many, tab: "all", query: "", files });
    expect(g.find((x) => x.key === "sessions")?.items).toHaveLength(8);
    expect(buildResults({ ...base, sessions: many, tab: "sessions", query: "", files })[0]?.items).toHaveLength(20);
  });
  it("flattens in display order", () => {
    const g = buildResults({ ...base, sessions: [s("1", "x", 1)], tab: "all", query: "", files });
    expect(flatten(g).map((i) => i.kind)).toEqual(["project", "project", "project", "session", "action", "action"]);
  });
});

describe("tabsFor", () => {
  it("offers Files only inside a session", () => {
    expect(tabsFor(true)).toContain("files");
    expect(tabsFor(false)).toEqual(["all", "projects", "sessions"]);
  });
});

describe("movement", () => {
  it("wraps Up and Down", () => {
    expect(moveActive(2, 3, 1)).toBe(0);
    expect(moveActive(0, 3, -1)).toBe(2);
    expect(moveActive(0, 0, 1)).toBe(-1);
  });
  it("wraps tabs", () => {
    expect(nextTab("files", 1)).toBe("all");
    expect(nextTab("all", -1)).toBe("files");
    expect(nextTab("sessions", 1, tabsFor(false))).toBe("all");
  });
  it("splits paths", () => {
    expect(splitPath("web/src/a.ts")).toEqual({ name: "a.ts", folder: "web/src" });
    expect(splitPath("a.ts")).toEqual({ name: "a.ts", folder: "" });
  });
});
