import { For, Show } from "solid-js";
import { patchFileHeader } from "../logic/tool-display";
import { type DiffLine, editToInlineDiff, patchToolToInlineDiffs, writeToInlineDiff } from "../logic/diff";
import { DiffCard } from "./diff-card";
import { BlockHeaderText, InlineToolRow } from "./inline-row";
import { parseInput } from "./read-renderer";
import { changeCounts, diagnosticLines, displayPath, headerFor } from "./tool-format";
import type { ToolRendererProps, ToolView } from "./types";

type Card = { path: string; lines: DiffLine[]; action?: "add" | "update" | "delete" };

/** Cards for a write/edit/patch input, or null when the input is not usable. */
export function cardsFor(tool: string, raw: string): Card[] | null {
  const input = parseInput(raw);
  if (!input) return null;
  const str = (k: string) => (typeof input[k] === "string" ? (input[k] as string) : undefined);
  if (tool === "patch") {
    const text = str("patchText");
    if (!text) return null;
    const sections = patchToolToInlineDiffs(text);
    return sections.length > 0 ? sections.map((s) => ({ path: s.path, lines: s.lines, action: s.action })) : null;
  }
  const path = str("path");
  if (!path) return null;
  if (tool === "write") {
    const content = str("content");
    return content === undefined ? null : [{ path, lines: writeToInlineDiff(content) }];
  }
  const oldS = str("oldString");
  const newS = str("newString");
  return oldS === undefined || newS === undefined ? null : [{ path, lines: editToInlineDiff(oldS, newS) }];
}

/** Block header of one card: `# Wrote`, `← Edit`, `# Created`, `# Deleted` or `← Patched`. */
function cardHeader(view: ToolView, card: Card): string {
  if (view.tool === "patch") {
    const type = card.action === "add" ? "add" : card.action === "delete" ? "delete" : "update";
    return patchFileHeader(type, card.path, displayPath);
  }
  return headerFor(view) ?? `← Edit ${displayPath(card.path)}`;
}

/** Renderer for `write`, `edit` and `patch`: one block card per changed file, with the OpenCode header. */
export function EditRenderer(props: ToolRendererProps) {
  const cards = () => cardsFor(props.view.tool, props.view.input);
  const fileMeta = (path: string) => {
    const files = props.view.metadata?.files;
    if (!Array.isArray(files)) return undefined;
    return files.find((f) => f && typeof f === "object" && [(f as Record<string, unknown>).file, (f as Record<string, unknown>).path, (f as Record<string, unknown>).relativePath].includes(path)) as Record<string, unknown> | undefined;
  };
  const counts = (path: string) => {
    const m = fileMeta(path);
    return m ? changeCounts({ additions: typeof m.additions === "number" ? m.additions : 0, deletions: typeof m.deletions === "number" ? m.deletions : 0 }) : undefined;
  };
  // While the input is still streaming there is no card: show the header alone (`# Preparing edit…`, `Patching`).
  const pendingText = () => (props.view.tool === "write" ? undefined : headerFor(props.view));
  return (
    <Show
      when={cards()}
      fallback={
        <Show when={pendingText()} fallback={<InlineToolRow view={props.view} />}>
          {(text) => (
            <div data-part="tool" data-status={props.view.status} class="px-1 py-0.5">
              <BlockHeaderText text={text()} status={props.view.status} />
            </div>
          )}
        </Show>
      }
    >
      {(list) => (
        <div class="space-y-2" data-edit-cards>
          <For each={list()}>
            {(c) => (
              <DiffCard
                memoryKey={`${props.part.id}:${c.path}`}
                tool={props.view.tool}
                path={c.path}
                header={cardHeader(props.view, c)}
                lines={c.lines}
                counts={counts(c.path)}
                diagnostics={diagnosticLines(props.view.metadata?.diagnostics, c.path)}
                status={props.view.status}
                sessionId={props.sessionId}
                messageId={props.part.message_id}
              />
            )}
          </For>
        </div>
      )}
    </Show>
  );
}
