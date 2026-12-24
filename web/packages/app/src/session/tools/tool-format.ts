// Shared helpers for the tool renderers: OpenCode inline-row data and color roles mapped to Bellu tokens.
import { blockHeader, canonicalToolName, inlineToolLabel, isDenied, toolDisplay } from "../logic/tool-display";
import { parseInput } from "./read-renderer";
import type { ToolView } from "./types";

type Rec = Record<string, unknown>;

/** The existing path display: Bellu shows tool paths as the tool reported them. */
export const displayPath = (path: string | undefined): string => path ?? "";

const str = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);

/** Bellu names its todo tool `todo`; OpenCode's display name is `todowrite`. */
const displayName = (tool: string): string => (tool === "todo" ? "todowrite" : tool);

export const toolInput = (view: ToolView): Rec => parseInput(view.input) ?? {};

export type Tone = "muted" | "warning" | "danger" | "denied";

/** Color role of an inline row: warning while awaiting permission, then danger, denied or muted. */
export function toneOf(view: Pick<ToolView, "status" | "error">): Tone {
  if (view.status === "awaiting_permission") return "warning";
  if (view.status === "error") return isDenied(view.error) ? "denied" : "danger";
  return "muted";
}

export function toneClass(tone: Tone): string {
  if (tone === "warning") return "text-warning";
  if (tone === "danger") return "text-danger";
  return "text-muted-foreground";
}

/** Metadata the label reads: the part's own, plus the subagent status the renderer supplies. */
export function labelMetadata(view: ToolView): Rec {
  const meta: Rec = { ...(view.metadata ?? {}) };
  if (canonicalToolName(view.tool) === "subagent") {
    meta.status = view.status === "completed" ? "completed" : view.status === "running" ? "running" : meta.status;
  }
  return meta;
}

function mainArgument(tool: string, input: Rec, view: ToolView): boolean {
  switch (toolDisplay(displayName(tool))) {
    case "read":
    case "write":
      return str(input.filePath ?? input.path) !== undefined && (tool !== "write" || view.status === "completed");
    case "glob":
    case "grep":
      return str(input.pattern) !== undefined;
    case "webfetch":
      return str(input.url) !== undefined;
    case "websearch":
      return str(input.query) !== undefined;
    case "subagent":
      return str(input.description) !== undefined;
    case "skill":
      return str(view.metadata?.name ?? input.id ?? input.name) !== undefined;
    case "question":
      return Array.isArray(input.questions) && input.questions.length > 0;
    case "todowrite":
      return view.status === "completed";
    default:
      return view.status === "completed";
  }
}

export type InlineRow = { icon: string; text: string; pending: boolean; spinner: boolean; tone: Tone };

/** Everything an Inline_Tool_Row shows for a tool part. */
export function inlineRow(view: ToolView): InlineRow {
  const input = toolInput(view);
  const meta = labelMetadata(view);
  const tool = displayName(view.tool);
  const base = inlineToolLabel(tool, input, meta, displayPath);
  const failed = view.status === "error";
  const complete = mainArgument(view.tool, input, view);
  const pending = !complete && !failed;
  let label = base.label;
  if (toolDisplay(tool) === "todowrite" && failed) label = "Todo update failed";
  let icon = base.icon;
  if (toolDisplay(tool) === "generic" && failed) icon = "✗";
  const tone = toneOf(view);
  const spinner = view.status === "running" || (pending && tone !== "warning");
  return { icon, text: pending ? base.pending : label, pending, spinner, tone };
}

/** Header string of a write, edit or patch block, from the shared pure function. */
export function headerFor(view: ToolView): string | undefined {
  return blockHeader(displayName(view.tool), toolInput(view), view.metadata ?? {}, view.status, displayPath);
}

/** `+A -D line(s)` counts of a change without a diff; undefined when unknown or zero. */
export function changeCounts(file: { additions?: number; deletions?: number }) {
  const additions = file.additions ?? 0;
  const deletions = file.deletions ?? 0;
  if (additions <= 0 && deletions <= 0) return undefined;
  return {
    additions: additions > 0 ? `+${additions}` : "",
    deletions: deletions > 0 ? `-${deletions}` : "",
    unit: additions + deletions === 1 ? " line" : " lines",
  };
}

/** Up to three error diagnostics for a file, as `Error [line:col] message`. */
export function diagnosticLines(diagnostics: unknown, path: string): string[] {
  if (!diagnostics || typeof diagnostics !== "object") return [];
  const list = (diagnostics as Rec)[path];
  if (!Array.isArray(list)) return [];
  const out: string[] = [];
  for (const item of list) {
    const d = item && typeof item === "object" ? (item as Rec) : undefined;
    const start = (d?.range as Rec | undefined)?.start as Rec | undefined;
    const line = start?.line;
    const ch = start?.character;
    if (d?.severity !== 1 || typeof line !== "number" || typeof ch !== "number" || typeof d.message !== "string" || !d.message) continue;
    out.push(`Error [${line + 1}:${ch + 1}] ${d.message}`);
    if (out.length === 3) break;
  }
  return out;
}

export interface ErrorView {
  /** The tool failed: label, icon and header use the danger color. */
  danger: boolean;
  /** The row can be clicked to show the error text. */
  clickable: boolean;
  /** The error text is visible. */
  showText: boolean;
}

/** OpenCode's failed-tool rule: danger when failed, error text only after a click and only when there is text. */
export function errorView(status: string, errorText: string | undefined, expanded: boolean): ErrorView {
  const danger = status === "error";
  const clickable = danger && !!errorText?.trim();
  return { danger, clickable, showText: clickable && expanded };
}
