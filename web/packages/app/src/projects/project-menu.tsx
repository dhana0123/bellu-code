import { cn, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@bellucode/ui";
import { Ellipsis } from "lucide-solid";
import { Show } from "solid-js";
import type { ProjectEntry } from "../shell/logic/projects";

const ITEM = "flex flex-col items-start gap-0.5 text-[13px] leading-4";

/** Why the current project cannot be closed. */
export const CLOSE_CURRENT_REASON = "The server's own project cannot be closed";

/** The "…" menu of a project heading in the sidebar. */
export function ProjectMenu(props: {
  project: ProjectEntry;
  onNewSession: () => void;
  onEdit: () => void;
  onClearNotifications: () => void;
  onClose: () => void;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        data-project-menu={props.project.key}
        aria-label={`Project menu of ${props.project.name}`}
        title="Project menu"
        class={cn(
          "inline-flex size-7 shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120",
          "opacity-0 hover:bg-hover hover:text-foreground focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
          "group-hover/heading:opacity-100 group-focus-within/heading:opacity-100 data-[expanded]:opacity-100",
        )}
      >
        <Ellipsis size={14} />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="w-52">
        <DropdownMenuItem data-menu="new-session" class={ITEM} onSelect={() => props.onNewSession()}>
          New session
        </DropdownMenuItem>
        <DropdownMenuItem data-menu="edit" class={ITEM} onSelect={() => props.onEdit()}>
          Edit project
        </DropdownMenuItem>
        <DropdownMenuItem data-menu="clear" class={ITEM} onSelect={() => props.onClearNotifications()}>
          Clear notifications
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem data-menu="close" class={ITEM} disabled={props.project.current} onSelect={() => props.onClose()}>
          Close project
          <Show when={props.project.current}>
            <span data-slot="reason" class="text-[12px] leading-4 text-muted-foreground">{CLOSE_CURRENT_REASON}</span>
          </Show>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
