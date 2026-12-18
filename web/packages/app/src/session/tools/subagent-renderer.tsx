import { SquareArrowOutUpRight } from "lucide-solid";
import { Show } from "solid-js";
import { sessionPath } from "../../shell/nav";
import { GenericRenderer } from "./generic-renderer";
import type { ToolRendererProps } from "./types";

/** Renderer for `subagent`/`task`: the generic card plus a link to the child session. */
export function SubagentRenderer(props: ToolRendererProps) {
  return (
    <GenericRenderer
      {...props}
      aside={
        <Show when={props.view.childSession}>
          {(id) => (
            <a
              href={sessionPath(id())}
              data-child-session={id()}
              class="me-2 inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-[12px] leading-4 text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              Open session <SquareArrowOutUpRight size={12} />
            </a>
          )}
        </Show>
      }
    />
  );
}
