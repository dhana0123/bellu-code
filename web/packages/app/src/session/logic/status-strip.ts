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
 * Text of the activity chip while a turn runs, from the newest live part: the tool being prepared or
 * run with its target ("Reading src/a.go", "Running npm test"), "Writing" while the reply streams,
 * otherwise "Thinking". Empty when no turn runs.
 */
export function activityText(live: Pick<LiveState, "preparing"> | undefined, busy: boolean, parts: readonly Part[] = []): string {
  if (!busy) return "";
  const preparing = live?.preparing[live.preparing.length - 1];
  if (preparing) return toolLabel(preparing.tool, preparing.input);
  for (let i = parts.length - 1; i >= 0; i--) {
    const p = parts[i]!;
    const v = describePart(p);
    if (v.kind === "tool") {
      if (v.status === "running" || v.status === "pending") return toolLabel(v.tool, v.input);
      return "Thinking"; // a tool just finished: the model is deciding what comes next
    }
    if (v.kind === "text" && v.text.trim() !== "") return "Writing";
    if (v.kind === "reasoning") return "Thinking";
  }
  return "Thinking";
}

const VERBS: Record<string, string> = {
  shell: "Running", bash: "Running", execute: "Running",
  read: "Reading", list: "Listing", glob: "Finding", grep: "Searching", seek: "Searching",
  edit: "Editing", write: "Writing", patch: "Editing", apply_patch: "Editing",
  webfetch: "Fetching", websearch: "Searching the web", subagent: "Delegating", task: "Delegating",
  todo: "Updating todos", question: "Asking", skill: "Using skill",
};

/** The value of the first argument that names what the tool works on, cut to one short line. */
function target(input: string): string {
  let args: Record<string, unknown> = {};
  try {
    const v = JSON.parse(input) as unknown;
    if (v && typeof v === "object") args = v as Record<string, unknown>;
  } catch {
    // arguments still streaming
  }
  for (const k of ["command", "path", "file_path", "filePath", "pattern", "query", "url", "description", "name"]) {
    const v = args[k];
    if (typeof v === "string" && v.trim() !== "") {
      const line = v.trim().split("\n")[0]!;
      return line.length > 48 ? line.slice(0, 47) + "…" : line;
    }
  }
  return "";
}

function toolLabel(tool: string, input = ""): string {
  const verb = VERBS[tool];
  const t = target(input);
  if (!verb) return t ? `${tool} ${t}` : tool;
  if (!t || verb.includes(" ")) return verb === "Running" ? "Running shell" : verb;
  return `${verb} ${t}`;
}
