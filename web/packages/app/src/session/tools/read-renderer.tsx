import { Show } from "solid-js";
import { imageSrc } from "../logic/attachments";
import { Collapsible, StatusIcon } from "./collapsible";
import { GenericRenderer } from "./generic-renderer";
import type { ToolRendererProps } from "./types";

const PREVIEW_LINES = 12;

/** Parses the tool input as a JSON object, or null when it is not one. */
export function parseInput(raw: string): Record<string, unknown> | null {
  try {
    const v: unknown = JSON.parse(raw);
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

function posInt(v: unknown): number | undefined {
  return typeof v === "number" && Number.isInteger(v) && v > 0 ? v : undefined;
}

/** Human line range for a read call, e.g. "lines 10-59" or "from line 10". Empty when the whole file is read. */
export function lineRange(offset?: number, limit?: number): string {
  if (offset && limit) return `lines ${offset}-${offset + limit - 1}`;
  if (offset) return `from line ${offset}`;
  if (limit) return `lines 1-${limit}`;
  return "";
}

/** Renderer for `read`: path, line range, output preview and an inline image when metadata carries one. */
export function ReadRenderer(props: ToolRendererProps) {
  const input = () => parseInput(props.view.input);
  const path = () => {
    const p = input()?.path;
    return typeof p === "string" && p ? p : "";
  };
  const range = () => lineRange(posInt(input()?.offset), posInt(input()?.limit));
  const image = () => {
    const m = props.view.metadata;
    if (!m || typeof m.mime !== "string" || typeof m.base64 !== "string") return null;
    return imageSrc({ name: path(), mime: m.mime, data: m.base64 });
  };
  const preview = () => (props.view.output ?? "").split("\n").slice(0, PREVIEW_LINES).join("\n");
  const more = () => Math.max(0, (props.view.output ?? "").split("\n").length - PREVIEW_LINES);
  return (
    <Show when={path()} fallback={<GenericRenderer {...props} />}>
      <Collapsible
        part="tool"
        status={props.view.status}
        open={props.view.status === "error"}
        header={
          <>
            <StatusIcon status={props.view.status} />
            <span class="font-mono text-xs">read</span>
            <span class="min-w-0 truncate font-mono text-xs text-muted-foreground" data-read-path>{path()}</span>
            <Show when={range()}>
              <span class="shrink-0 text-xs text-muted-foreground" data-read-range>{range()}</span>
            </Show>
          </>
        }
      >
        <Show when={image()}>
          {(src) => <img data-read-image src={src()} alt={path()} class="max-h-64 max-w-full rounded-md border border-hairline" />}
        </Show>
        <Show when={!image() && preview()}>
          <pre data-tool-output class="overflow-x-auto rounded-md bg-layer-2 p-2 font-mono text-xs">{preview()}</pre>
          <Show when={more() > 0}>
            <div class="text-xs text-muted-foreground" data-read-more>{more()} more lines</div>
          </Show>
        </Show>
        <Show when={props.view.error}>
          <pre data-tool-error role="alert" class="overflow-x-auto rounded-md bg-danger/10 p-2 font-mono text-xs text-danger">{props.view.error}</pre>
        </Show>
      </Collapsible>
    </Show>
  );
}
