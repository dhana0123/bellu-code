import { describe, expect, it } from "vitest";
import { projectSections } from "./projects-page";

const p = (key: string, name: string, root = `/w/${key}`) => ({ key, name, root, hue: "blue", missing: false }) as never;
const s = (id: string, project_id: string, title: string, time_updated: number, busy = false) => ({ id, project_id, title, time_updated, busy }) as never;
const projects = [p("a", "Shop"), p("b", "Api", "/srv/api"), p("c", "Empty")];
const sessions = [s("1", "a", "Fix cart", 100), s("2", "a", "Login bug", 300, true), s("3", "b", "Rate limit", 200)];
const none = () => Number.POSITIVE_INFINITY;
const keys = (out: ReturnType<typeof projectSections>) => out.map((x) => [x.project.key, x.sessions.map((y) => y.id)]);

describe("projectSections", () => {
  it("lists every project with its sessions newest first", () => {
    expect(keys(projectSections(projects, sessions, "", "all", none, 1000))).toEqual([["a", ["2", "1"]], ["b", ["3"]], ["c", []]]);
  });
  it("matches a project by name or folder, or sessions by title", () => {
    expect(keys(projectSections(projects, sessions, "SRV", "all", none, 1000))).toEqual([["b", ["3"]]]);
    expect(keys(projectSections(projects, sessions, "cart", "all", none, 1000))).toEqual([["a", ["1"]]]);
    expect(keys(projectSections(projects, sessions, "empty", "all", none, 1000))).toEqual([["c", []]]);
  });
  it("filters running, unread and this week, dropping projects left empty", () => {
    expect(keys(projectSections(projects, sessions, "", "running", none, 1000))).toEqual([["a", ["2"]]]);
    expect(keys(projectSections(projects, sessions, "", "unread", (id) => (id === "b" ? 150 : 1e9), 1000))).toEqual([["b", ["3"]]]);
    const week = 7 * 24 * 3600 * 1000;
    expect(keys(projectSections(projects, sessions, "", "week", none, 250 + week))).toEqual([["a", ["2"]]]);
  });
});
