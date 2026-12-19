import { describe, expect, it } from "vitest";
import type { ProjectInfo } from "@bellucode/client";
import { mergeProjects } from "../../projects/logic/merge";
import { moveActive, searchSessions } from "./search";

const s = (id: string, title: string, project_id: string, time_updated: number) => ({ id, title, project_id, time_updated });
const sessions = [s("a", "Fix Auth bug", "p1", 1), s("b", "Docs", "p2", 5), s("c", "auth tokens", "p2", 3)];
const info = (id: string, name: string): ProjectInfo => ({ id, name, root: `/work/${id}`, color: "", current: false, git: false, last_used: 0, time_created: 0 });
const projects = new Map(mergeProjects([info("p1", "Alpha"), info("p2", "Beta Auth")], sessions).map((p) => [p.key, p]));

describe("searchSessions", () => {
  it("lists all in scope newest first for empty or blank query", () => {
    expect(searchSessions(sessions, "  ", projects).map((x) => x.id)).toEqual(["b", "c", "a"]);
    expect(searchSessions(sessions, "", projects, "p2").map((x) => x.id)).toEqual(["b", "c"]);
  });
  it("matches title or project name, case-insensitive, trimmed", () => {
    expect(searchSessions(sessions, " AUTH ", projects).map((x) => x.id)).toEqual(["b", "c", "a"]);
    expect(searchSessions(sessions, "alpha", projects).map((x) => x.id)).toEqual(["a"]);
  });
  it("respects scope and returns empty when nothing matches", () => {
    expect(searchSessions(sessions, "auth", projects, "p1").map((x) => x.id)).toEqual(["a"]);
    expect(searchSessions(sessions, "zzz", projects)).toEqual([]);
  });
});

describe("moveActive", () => {
  it("wraps in both directions", () => {
    expect(moveActive(2, 3, "down")).toBe(0);
    expect(moveActive(0, 3, "up")).toBe(2);
    expect(moveActive(0, 3, "down")).toBe(1);
  });
  it("starts at the first or last when nothing is active", () => {
    expect(moveActive(-1, 3, "down")).toBe(0);
    expect(moveActive(-1, 3, "up")).toBe(2);
  });
  it("returns -1 for an empty list", () => {
    expect(moveActive(0, 0, "down")).toBe(-1);
  });
});
