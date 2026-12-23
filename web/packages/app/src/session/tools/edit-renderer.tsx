import { For, Show } from "solid-js";
import { type DiffLine, editToInlineDiff, patchToolToInlineDiffs, writeToInlineDiff } from "../logic/diff";
import { DiffCard } from "./diff-card";
import { GenericRenderer } from "./generic-renderer";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";

type Card = { path: string; lines: DiffLine[] };

/** Cards for a write/edit/patch input, or null when the input is not usable. */
export function cardsFor(tool: string, raw: string): Card[] | null {
  const input = parseInput(raw);
  if (!input) return null;
  const str = (k: string) => (typeof input[k] === "string" ? (input[k] as string) : undefined);
  if (tool === "patch") {
    const text = str("patchText");
    if (!text) return null;
    const sections = patchToolToInlineDiffs(text);
    return sections.length > 0 ? sections.map((s) => ({ path: s.path, lines: s.lines })) : null;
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

/** Renderer for `write`, `edit` and `patch`: one Inline_Diff card per changed file. */
export function EditRenderer(props: ToolRendererProps) {
  const cards = () => cardsFor(props.view.tool, props.view.input);
  return (
    <Show when={cards()} fallback={<GenericRenderer {...props} />}>
      {(list) => (
        <div class="space-y-2" data-edit-cards>
          <For each={list()}>
            {(c) => <DiffCard memoryKey={`${props.part.id}:${c.path}`} tool={props.view.tool} path={c.path} lines={c.lines} status={props.view.status} sessionId={props.sessionId} messageId={props.part.message_id} />}
          </For>
        </div>
      )}
    </Show>
  );
}
