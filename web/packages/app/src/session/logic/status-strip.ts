import type { Part } from "@bellucode/client";
import { describePart } from "../parts";
import { parseTodos, type TodoEntry } from "../tools/todo-renderer";
import type { LiveState } from "./deltas";

export type TodoCounts = { done: number; total: number; active?: TodoEntry };

export type RunningSubagent = { partId: string; sessionId: string; tool: string };

/** The newest todo list in the session (parts in order), or [] when none exists. */
export function latestTodos(parts: readonly Part[]): TodoEntry[] {
  for (let i = parts.length - 1; i >= 0; i--) {
    const p = parts[i]!;
    if (p.type !== "tool") continue;
    const v = describePart(p);
    if (v.kind !== "tool" || v.tool !== "todo") continue;
    const list = parseTodos(v.input, v.metadata);
    if (list) return list;
  }
  return [];
}

/** Completed and total counts, plus the first in-progress item. The pill hides when total is 0. */
export function todoCounts(todos: readonly TodoEntry[]): TodoCounts {
  const active = todos.find((t) => t.status === "in_progress");
  return {
    done: todos.filter((t) => t.status === "completed").length,
    total: todos.length,
    ...(active ? { active } : {}),
  };
}

/** Subagent tool parts whose status is running, in source order, one entry per part. */
export function runningSubagents(parts: readonly Part[]): RunningSubagent[] {
  const out: RunningSubagent[] = [];
  for (const p of parts) {
    if (p.type !== "tool") continue;
    const v = describePart(p);
    if (v.kind === "tool" && v.childSession && v.status === "running") {
      out.push({ partId: v.id, sessionId: v.childSession, tool: v.tool });
    }
  }
  return out;
}

/**
 * Text of the activity chip while a turn runs: the tool the model is preparing or running,
 * otherwise "Thinking". Empty when no turn runs.
 */
export function activityText(live: Pick<LiveState, "preparing"> | undefined, busy: boolean, parts: readonly Part[] = []): string {
  if (!busy) return "";
  const preparing = live?.preparing[live.preparing.length - 1];
  if (preparing) return toolLabel(preparing.tool);
  for (let i = parts.length - 1; i >= 0; i--) {
    const p = parts[i]!;
    if (p.type !== "tool") continue;
    const v = describePart(p);
    if (v.kind === "tool" && v.status === "running") return toolLabel(v.tool);
  }
  return "Thinking";
}

function toolLabel(tool: string): string {
  return tool === "shell" ? "Running shell" : tool;
}
