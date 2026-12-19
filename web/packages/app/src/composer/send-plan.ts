import type { CommandInfo, FileRef } from "@bellucode/client";
import { resolveMentions, type MentionTarget } from "./logic/mention";
import { parseSlash } from "./logic/slash";

export interface MentionPlan {
  /** The visible text plus one `Session: <title> (<id>)` line per mentioned session. */
  text: string;
  files: FileRef[];
  agents: string[];
}

/** Resolves the mentions in `text` against the targets picked from the popup. The typed text is kept as is. */
export function planMentions(text: string, known: MentionTarget[]): MentionPlan {
  const { files, agents, sessions } = resolveMentions(text, known);
  const lines = sessions.map((s) => `Session: ${s.label} (${s.value})`);
  return { text: lines.length ? `${text}\n${lines.join("\n")}` : text, files, agents };
}

/** A leading `/name args` that names a known command; undefined for anything else. */
export function matchCommand(text: string, commands: readonly CommandInfo[]): { command: CommandInfo; args: string } | undefined {
  const parsed = parseSlash(text, text.length);
  if (!parsed) return undefined;
  const command = commands.find((c) => c.name === parsed.name);
  return command ? { command, args: parsed.args.trim() } : undefined;
}
