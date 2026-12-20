import type { ScanRoot } from "@bellucode/client";
import { describe, expect, it, vi } from "vitest";
import { createProjectsStore } from "../projects/store";
import { startSession } from "../projects/start";
import { createShellOpenScan } from "./shell-open-scan";

const ok = { status: "started" } as never;

describe("createShellOpenScan", () => {
  it("scans a directory using cached roots and skips when auto-scan is off", async () => {
    const roots = vi.fn(async () => ({ items: [{ path: "/off", autoScan: false } as ScanRoot] }));
    const startProject = vi.fn(async () => ok);
    const open = createShellOpenScan({ api: { roots, startProject } });
    await open.openProject("/a");
    await open.openProject("/off");
    expect(startProject).toHaveBeenCalledTimes(1);
    expect(roots).toHaveBeenCalledTimes(1);
  });

  it("tolerates an absent scans API", async () => {
    const log = vi.fn();
    await expect(createShellOpenScan({ api: {}, log }).openProject("/a")).resolves.toBeUndefined();
  });
});

describe("hook call sites", () => {
  it("ProjectsStore.add and startSession open the project", async () => {
    const openProject = vi.fn(async () => undefined);
    const project = { id: "p", root: "/r", missing: undefined };
    const client = {
      project: { create: async () => project },
      session: { create: async () => ({ id: "s" }) },
    } as never;
    await createProjectsStore(client, { openProject }).add("/r");
    expect(openProject).toHaveBeenLastCalledWith("/r", { missing: undefined });
    const sel = { location: "local", projectId: "p", target: { kind: "local-repo" } } as const;
    await startSession(client, sel, async () => undefined, { openScan: { openProject }, project: () => project });
    expect(openProject).toHaveBeenCalledTimes(2);
  });
});
