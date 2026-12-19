import { describe, expect, it } from "vitest";
import {
  readCollapsed, readHomeProject, readSecurityOpen, readSeen, readSelection, readUsedProjects, writeCollapsed,
  writeHomeProject, writeSecurityOpen, writeSeen, writeSelection, writeUsedProjects,
} from "./storage";

function mem(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init));
  return { m, getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
}

describe("view state storage", () => {
  it("round-trips under bellu.* keys", () => {
    const st = mem();
    writeCollapsed(true, st);
    writeSecurityOpen(true, st);
    writeHomeProject("p1", st);
    expect(readCollapsed(st)).toBe(true);
    expect(readSecurityOpen(st)).toBe(true);
    expect(readHomeProject(st)).toBe("p1");
    expect([...st.m.keys()].sort()).toEqual(["bellu.home.project", "bellu.nav.collapsed", "bellu.nav.security-open"]);
    writeCollapsed(false, st);
    expect(st.m.get("bellu.nav.collapsed")).toBe("0");
  });
  it("defaults on missing or unknown values", () => {
    const st = mem({ "bellu.nav.collapsed": "yes", "bellu.nav.security-open": "2" });
    expect(readCollapsed(st)).toBe(false);
    expect(readSecurityOpen(st)).toBe(false);
    expect(readHomeProject(st)).toBe("");
  });
  it("tolerates throwing or absent storage", () => {
    const bad = { getItem: () => { throw new Error("x"); }, setItem: () => { throw new Error("x"); } };
    expect(readCollapsed(bad)).toBe(false);
    expect(() => writeCollapsed(true, bad)).not.toThrow();
    expect(() => readHomeProject()).not.toThrow();
  });
});

describe("project storage keys", () => {
  it("round-trips used set, selection and seen markers under bellu.projects.*", () => {
    const st = mem();
    writeUsedProjects(["a", "b"], st);
    writeSelection({ location: "local", projectId: "a", target: { kind: "new-worktree" } }, st);
    writeSeen({ a: 5 }, st);
    expect(readUsedProjects(st)).toEqual(["a", "b"]);
    expect(readSelection("x", st).target.kind).toBe("new-worktree");
    expect(readSeen(st)).toEqual({ a: 5 });
    expect([...st.m.keys()].sort()).toEqual(["bellu.projects.seen", "bellu.projects.selection", "bellu.projects.used"]);
  });
  it("reads empty storage as defaults", () => {
    expect(readUsedProjects(mem())).toEqual([]);
    expect(readSelection("cur", mem()).projectId).toBe("cur");
    expect(readSeen(mem())).toEqual({});
  });
});
