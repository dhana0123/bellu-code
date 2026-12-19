import type { Event, ProjectInfo } from "@bellucode/client";
import fc from "fast-check";
import { createRoot } from "solid-js";
import { describe, expect, it, vi } from "vitest";
import type { BelluClient } from "../events/provider";
import { createProjectsStore } from "./store";

const info = (id: string, name = id): ProjectInfo => ({
  id, name, root: `/work/${id}`, color: "", current: false, git: false, last_used: 0, time_created: 1,
});
const clientWith = (project: unknown) => ({ project }) as unknown as BelluClient;
const updated = (project: ProjectInfo) => ({ type: "project.updated", data: { project } }) as Event;
const deleted = (id: string) => ({ type: "project.deleted", data: { id } }) as Event;
const resync = () => ({ type: "server.resync", data: {} }) as unknown as Event;

describe("projects store", () => {
  it("loads the list and tolerates a client without project operations", async () => {
    await createRoot(async (dispose) => {
      const store = createProjectsStore(clientWith({ list: async () => ({ data: [info("a")] }) }));
      await store.reload();
      expect(store.list().map((p) => p.id)).toEqual(["a"]);
      expect(store.loaded()).toBe(true);

      const bare = createProjectsStore({} as BelluClient);
      await bare.reload();
      expect(bare.list()).toEqual([]);
      expect(bare.loaded()).toBe(true);
      expect(bare.error()).toBeNull();
      await expect(bare.add("/x")).rejects.toThrow();
      dispose();
    });
  });

  it("keeps the old list and reports the error when the load fails", async () => {
    await createRoot(async (dispose) => {
      const list = vi.fn().mockResolvedValueOnce({ data: [info("a")] }).mockRejectedValueOnce(new Error("down"));
      const store = createProjectsStore(clientWith({ list }));
      await store.reload();
      await store.reload();
      expect(store.list().map((p) => p.id)).toEqual(["a"]);
      expect(store.error()).toBeInstanceOf(Error);
      dispose();
    });
  });

  it("add, update and close call the server and change the list", async () => {
    await createRoot(async (dispose) => {
      const create = vi.fn(async () => info("n", "New"));
      const update = vi.fn(async (_id: string, patch: { name?: string }) => info("n", patch.name ?? "?"));
      const del = vi.fn(async () => undefined);
      const store = createProjectsStore(clientWith({ list: async () => ({ data: [] }), create, update, delete: del }));
      await store.add("/work/n", { create: true, name: "New" });
      expect(create).toHaveBeenCalledWith({ path: "/work/n", create: true, name: "New" });
      expect(store.list().map((p) => p.name)).toEqual(["New"]);
      await store.update("n", { name: "Renamed" });
      expect(store.list().map((p) => p.name)).toEqual(["Renamed"]);
      await store.close("n");
      expect(del).toHaveBeenCalledWith("n");
      expect(store.list()).toEqual([]);
      dispose();
    });
  });

  /** Feature: multi-project-workspaces, Property 18: Project store follows events. Validates: Requirements 17.3, 17.4, 17.5 */
  it("follows project events like a keyed map and replaces the list on resync", async () => {
    const id = fc.constantFrom("a", "b", "c", "d", "e");
    const proj = fc.record({ id, name: fc.string({ minLength: 1, maxLength: 8 }) }).map((p) => info(p.id, p.name));
    const step = fc.oneof(
      proj.map((p) => ({ kind: "updated" as const, p })),
      id.map((i) => ({ kind: "deleted" as const, i })),
      fc.uniqueArray(proj, { selector: (p) => p.id, maxLength: 5 }).map((l) => ({ kind: "resync" as const, l })),
    );
    await fc.assert(
      fc.asyncProperty(fc.uniqueArray(proj, { selector: (p) => p.id, maxLength: 5 }), fc.array(step, { maxLength: 20 }), async (initial, steps) => {
        await createRoot(async (dispose) => {
          let server: readonly ProjectInfo[] = initial;
          const store = createProjectsStore(clientWith({ list: async () => ({ data: server }) }));
          await store.reload();
          const model = new Map(initial.map((p) => [p.id, p] as const));
          for (const s of steps) {
            if (s.kind === "updated") {
              store.handle(updated(s.p));
              model.set(s.p.id, s.p);
            } else if (s.kind === "deleted") {
              store.handle(deleted(s.i));
              model.delete(s.i);
            } else {
              server = s.l;
              store.handle(resync());
              await new Promise((r) => setTimeout(r, 0));
              model.clear();
              for (const p of s.l) model.set(p.id, p);
            }
            expect(new Map(store.list().map((p) => [p.id, p] as const))).toEqual(model);
            expect(store.list()).toHaveLength(model.size);
          }
          dispose();
        });
      }),
      { numRuns: 100 },
    );
  });
});
