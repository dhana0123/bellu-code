import type { Part } from "@bellucode/client";
import { rowKey, rowParts, type Row } from "./rows";

export interface RowKeeper {
  /** Returns rows with previous objects reused where structurally equal, and a stable key per row. */
  keep(rows: Row[]): { rows: Row[]; keys: string[] };
}

function samePart(a: Part, b: Part): boolean {
  if (a === b) return true;
  if (a.id !== b.id) return false;
  const left = a as unknown as Record<string, unknown>;
  const right = b as unknown as Record<string, unknown>;
  const keys = Object.keys(left);
  if (keys.length !== Object.keys(right).length) return false;
  return keys.every((k) => left[k] === right[k]);
}

function sameParts(a: readonly Part[], b: readonly Part[]): boolean {
  return a.length === b.length && a.every((p, i) => samePart(p, b[i]!));
}

function sameRow(a: Row, b: Row): boolean {
  if (a === b) return true;
  if (a.kind !== b.kind) return false;
  if (a.kind === "exploration" && b.kind === "exploration") return sameParts(a.parts, b.parts) && sameParts(a.pinned, b.pinned);
  if (a.kind === "activity" && b.kind === "activity") {
    return (
      sameParts(a.parts, b.parts) &&
      sameParts(a.pinned, b.pinned) &&
      a.children.length === b.children.length &&
      a.children.every((c, i) => sameRow(c, b.children[i]!))
    );
  }
  if ("part" in a && "part" in b) return samePart(a.part, b.part);
  return false;
}

const isGroup = (row: Row) => row.kind === "exploration" || row.kind === "activity";

export function createRowKeeper(): RowKeeper {
  let previous = new Map<string, Row>();
  let partKeys = new Map<string, string>();

  return {
    keep(rows) {
      const used = new Set<string>();
      const nextPartKeys = new Map<string, string>();
      const nextRows = new Map<string, Row>();
      const keys: string[] = [];
      const out: Row[] = [];

      for (const row of rows) {
        const parts = rowParts(row);
        let key = rowKey(row);
        if (isGroup(row)) {
          const inherited = parts.map((p) => partKeys.get(p.id)).find((k): k is string => k !== undefined);
          if (inherited !== undefined && !used.has(inherited)) key = inherited;
        }
        // Distinct rows never share a key.
        if (used.has(key)) {
          const base = key;
          let n = 1;
          while (used.has(key)) key = `${base}#${n++}`;
        }
        used.add(key);
        for (const p of parts) nextPartKeys.set(p.id, key);

        const before = previous.get(key);
        const kept = before && sameRow(before, row) ? before : row;
        nextRows.set(key, kept);
        keys.push(key);
        out.push(kept);
      }

      previous = nextRows;
      partKeys = nextPartKeys;
      return { rows: out, keys };
    },
  };
}
