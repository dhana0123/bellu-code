import { SquareArrowOutUpRight } from "lucide-solid";
import { Show } from "solid-js";
import { sessionPath } from "../../shell/nav";
import { ErrorToggle, InlineLine } from "./inline-row";
import type { ToolRendererProps } from "./types";

/**
 * Renderer for `subagent`/`task`: one OpenCode row (`<Agent> Subagent — <description> · <model> · $<cost>`) and a link to
 * the child session. The label reads model and cost from the part metadata and the status from the part.
 */
export function SubagentRenderer(props: ToolRendererProps) {
  return (
    <div data-part="tool" data-status={props.view.status} class="px-1 py-0.5">
    <div class="flex items-center gap-2">
      <div class="min-w-0 flex-1">
        <ErrorToggle view={props.view} partId={props.part.id}>
          <InlineLine view={props.view} />
        </ErrorToggle>
      </div>
      <Show when={props.view.childSession}>
        {(id) => (
          <a
            href={sessionPath(id())}
            data-child-session={id()}
            class="inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            Open session <SquareArrowOutUpRight size={12} />
          </a>
        )}
      </Show>
    </div>
    </div>
  );
}
