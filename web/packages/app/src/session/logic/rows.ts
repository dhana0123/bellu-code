import type { Message, Part } from "@bellucode/client";
import { describePart } from "../parts";

export type Row =
  | { kind: "text"; part: Part }
  | { kind: "thought"; part: Part }
  | { kind: "tool"; part: Part }
  | { kind: "tool-group"; parts: Part[] }
  | { kind: "attachment"; part: Part }
  | { kind: "compaction" | "finish"; part: Part };

/** Tools that fold into a group when two or more run back to back. */
export const GROUPABLE = new Set(["read", "list", "glob", "grep", "webfetch", "websearch", "seek", "shell", "worktree", "schedule", "skill", "codemode"]);
/** Tools that always render on their own. */
export const STANDALONE = new Set(["write", "edit", "patch", "subagent", "task", "question", "artifact", "todo"]);

function toolName(part: Part): string {
  const view = describePart(part);
  return view.kind === "tool" ? view.tool : "";
}

const isGroupable = (part: Part): boolean => part.type === "tool" && GROUPABLE.has(toolName(part)) && !STANDALONE.has(toolName(part));

/** Turn a run of parts (one turn, in order) into rows. 2+ consecutive groupable tools become one tool-group row. */
export function toRows(parts: readonly Part[]): Row[] {
  const rows: Row[] = [];
  let run: Part[] = [];
  const flush = () => {
    if (run.length === 1) rows.push({ kind: "tool", part: run[0]! });
    else if (run.length > 1) rows.push({ kind: "tool-group", parts: run });
    run = [];
  };
  for (const part of parts) {
    if (isGroupable(part)) {
      run.push(part);
      continue;
    }
    flush();
    switch (part.type) {
      case "text":
        rows.push({ kind: "text", part });
        break;
      case "reasoning":
        rows.push({ kind: "thought", part });
        break;
      case "tool":
        rows.push({ kind: "tool", part });
        break;
      case "attachment":
        rows.push({ kind: "attachment", part });
        break;
      case "compaction":
      case "finish":
        rows.push({ kind: part.type, part });
        break;
    }
  }
  flush();
  return rows;
}

/** A user message on its own, or the consecutive assistant messages of one turn. */
export type Turn = { kind: "user"; message: Message } | { kind: "assistant"; messages: Message[] };

/** Group messages (in order) into turns: consecutive assistant messages sharing a `turn_id` form one turn. */
export function turnsOf(messages: readonly Message[]): Turn[] {
  const turns: Turn[] = [];
  for (const message of messages) {
    if (message.role === "user") {
      turns.push({ kind: "user", message });
      continue;
    }
    const last = turns[turns.length - 1];
    if (last?.kind === "assistant" && message.turn_id && last.messages[0]?.turn_id === message.turn_id) {
      last.messages.push(message);
    } else {
      turns.push({ kind: "assistant", messages: [message] });
    }
  }
  return turns;
}
/** Rows for one assistant turn: parts of all its messages are joined in order first, so a tool group can span messages. */
export function turnRows(messages: readonly Message[], parts: Readonly<Record<string, readonly Part[]>>): Row[] {
  return toRows(messages.flatMap((m) => parts[m.id] ?? []));
}
