/** Where sessions run. Only this computer exists; later releases can add server ids. */
export type Location = "local";
export type Target = { kind: "local-repo" } | { kind: "new-worktree" } | { kind: "worktree"; directory: string };
export interface Selection {
  location: Location;
  projectId: string;
  target: Target;
}

export const localSelection = (projectId: string): Selection => ({
  location: "local",
  projectId,
  target: { kind: "local-repo" },
});

export function serializeSelection(sel: Selection): string {
  return JSON.stringify(sel);
}

function parseTarget(v: unknown): Target | null {
  if (!v || typeof v !== "object") return null;
  const t = v as { kind?: unknown; directory?: unknown };
  if (t.kind === "local-repo") return { kind: "local-repo" };
  if (t.kind === "new-worktree") return { kind: "new-worktree" };
  if (t.kind === "worktree" && typeof t.directory === "string" && t.directory !== "") {
    return { kind: "worktree", directory: t.directory };
  }
  return null;
}

/** Reads a stored selection; anything invalid gives this computer, the fallback project and "Local repository". */
export function parseSelection(raw: string | null, fallbackProjectId = ""): Selection {
  try {
    const v = JSON.parse(raw ?? "null") as { location?: unknown; projectId?: unknown; target?: unknown } | null;
    const target = parseTarget(v?.target);
    if (v && v.location === "local" && typeof v.projectId === "string" && v.projectId !== "" && target) {
      return { location: "local", projectId: v.projectId, target };
    }
  } catch {
    /* fall through to the default */
  }
  return localSelection(fallbackProjectId);
}

/** The stored selection when its project is listed and present on disk, else the current project. */
export function resolveSelection(
  sel: Selection,
  projects: readonly { key: string; missing: boolean }[],
  currentId: string,
): Selection {
  const p = projects.find((x) => x.key === sel.projectId);
  return p && !p.missing ? sel : localSelection(currentId);
}
