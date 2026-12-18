import type { Part } from "@bellucode/client";

export type ToolStatus = "pending" | "running" | "completed" | "error" | string;

/** A part decoded into what the timeline shows. Unknown shapes degrade to "unknown", never throw. */
export type PartView =
  | { kind: "text"; id: string; text: string }
  | { kind: "reasoning"; id: string; text: string }
  | { kind: "tool"; id: string; tool: string; status: ToolStatus; input: string; output?: string; error?: string; childSession?: string; metadata?: Record<string, unknown> }
  | { kind: "attachment"; id: string; name: string; mime?: string; url?: string; data?: string }
  | { kind: "compaction"; id: string; summary: string }
  | { kind: "finish"; id: string; reason: string }
  | { kind: "unknown"; id: string; type: string };

const SUBAGENT_TOOLS = new Set(["subagent", "task"]);
const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" ? (v as Record<string, unknown>) : {});
const str = (v: unknown): string => (typeof v === "string" ? v : "");

function pretty(input: unknown): string {
  if (input === undefined || input === null) return "";
  if (typeof input === "string") return input;
  try {
    return JSON.stringify(input, null, 2);
  } catch {
    return String(input);
  }
}

export function describePart(part: Part): PartView {
  const d = rec(part.data);
  switch (part.type) {
    case "text":
      return { kind: "text", id: part.id, text: str(d.text) };
    case "reasoning":
      return { kind: "reasoning", id: part.id, text: str(d.text) };
    case "tool": {
      const output = str(d.output);
      const error = str(d.error);
      const tool = str(d.tool) || "tool";
      // Subagent rows (and older `task` rows) carry the child session id in their metadata.
      const childSession = SUBAGENT_TOOLS.has(tool) ? str(rec(d.metadata).session_id) : "";
      const metadata = d.metadata && typeof d.metadata === "object" && !Array.isArray(d.metadata) ? (d.metadata as Record<string, unknown>) : undefined;
      return {
        kind: "tool",
        id: part.id,
        tool,
        status: str(d.status) || "pending",
        input: pretty(d.input),
        ...(output ? { output } : {}),
        ...(error ? { error } : {}),
        ...(childSession ? { childSession } : {}),
        ...(metadata ? { metadata } : {}),
      };
    }
    case "attachment":
      return {
        kind: "attachment",
        id: part.id,
        name: str(d.name) || str(d.filename) || "attachment",
        ...(str(d.mime) ? { mime: str(d.mime) } : {}),
        ...(str(d.url) ? { url: str(d.url) } : {}),
        ...(str(d.data) ? { data: str(d.data) } : {}),
      };
    case "compaction":
      return { kind: "compaction", id: part.id, summary: str(d.summary) };
    case "finish":
      return { kind: "finish", id: part.id, reason: str(d.reason) };
    default:
      return { kind: "unknown", id: part.id, type: part.type };
  }
}
/** Markdown for the Copy action: the text Parts in order, one blank line apart. */
export function copyMarkdown(parts: Part[]): string {
  return parts
    .map(describePart)
    .flatMap((v) => (v.kind === "text" && v.text.trim() !== "" ? [v.text] : []))
    .join("\n\n");
}
