import { ProjectTile, cn } from "@bellucode/ui";
import { useNavigate } from "@solidjs/router";
import { CircleHelp, FolderPlus, Layers, Settings, SquarePen } from "lucide-solid";
import { For, type JSX } from "solid-js";
import type { ProjectEntry } from "../shell/logic/projects";

const ROW =
  "flex h-7 w-full min-w-0 shrink-0 cursor-default items-center gap-2 rounded-md bg-transparent px-1.5 text-start text-[13px] leading-4 " +
  "font-regular text-muted-foreground transition-[background-color,color,box-shadow] duration-120 ease-in-out " +
  "hover:bg-layer-1 hover:text-foreground focus-visible:bg-layer-1 focus-visible:text-foreground focus-visible:outline-none " +
  "focus-visible:shadow-[inset_0_0_0_0.5px_var(--color-hairline-strong)] disabled:opacity-60";
const ROW_SELECTED = "bg-layer-3 text-foreground hover:bg-layer-3";
const LABEL = "min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap";
// While the row is hovered the label fades out under the action buttons.
const LABEL_FADE =
  "group-hover/project:[mask-image:linear-gradient(to_right,black_0,black_calc(100%-44px),transparent_calc(100%-36px))] " +
  "group-focus-within/project:[mask-image:linear-gradient(to_right,black_0,black_calc(100%-44px),transparent_calc(100%-36px))]";

function IconButton(props: { label: string; onClick?: () => void; disabled?: boolean; title?: string; children: JSX.Element; class?: string }) {
  return (
    <button
      type="button"
      aria-label={props.label}
      title={props.title ?? props.label}
      disabled={props.disabled}
      onClick={() => props.onClick?.()}
      class={cn(
        "inline-flex shrink-0 items-center justify-center rounded-md text-icon-muted transition-colors duration-120",
        "hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:opacity-60",
        props.class,
      )}
    >
      {props.children}
    </button>
  );
}

export interface ProjectsRailProps {
  projects: readonly ProjectEntry[];
  selected?: string;
  onSelect: (key: string | undefined) => void;
}

/** Projects column of the Home screen. */
export function ProjectsRail(props: ProjectsRailProps) {
  const navigate = useNavigate();
  return (
    <aside
      aria-label="Projects"
      class="mt-2.5 flex min-h-0 min-w-0 flex-col gap-4 overflow-hidden lg:sticky lg:top-0 lg:mt-0 lg:h-full lg:self-start lg:border-e lg:border-hairline lg:ps-4 lg:pt-4"
    >
      <div class="flex h-7 min-w-0 shrink-0 items-center justify-between ps-1.5 pe-3 lg:h-9">
        <h2 class="text-[13px] leading-4 font-medium text-muted-foreground">Projects</h2>
        <IconButton label="Add project" class="size-9" onClick={() => navigate("/new-session")}>
          <FolderPlus size={18} />
        </IconButton>
      </div>

      <div class="flex min-h-0 min-w-0 flex-1 flex-col gap-1 overflow-y-auto pe-3">
        <button
          type="button"
          data-project-row="all"
          aria-current={props.selected === undefined ? "page" : undefined}
          class={cn(ROW, "mb-1", props.selected === undefined && ROW_SELECTED)}
          onClick={() => props.onSelect(undefined)}
        >
          <Layers size={16} class="shrink-0 text-icon-muted" />
          <span class={LABEL}>All projects</span>
        </button>
        <For each={props.projects}>
          {(project) => {
            const selected = () => props.selected === project.key;
            return (
              <div class="group/project relative flex h-7 min-w-0 items-center rounded-md">
                <button
                  type="button"
                  data-project-row={project.key}
                  aria-current={selected() ? "page" : undefined}
                  class={cn(ROW, selected() && ROW_SELECTED)}
                  onClick={() => props.onSelect(selected() ? undefined : project.key)}
                >
                  <ProjectTile hue={project.hue} label={project.name} />
                  <span class={cn(LABEL, LABEL_FADE)}>{project.name}</span>
                </button>
                <div
                  class={cn(
                    "pointer-events-none absolute inset-y-0 end-1 flex items-center gap-1 rounded-e-md ps-2 opacity-0 transition-opacity duration-120",
                    "group-hover/project:pointer-events-auto group-hover/project:opacity-100 focus-within:pointer-events-auto focus-within:opacity-100",
                  )}
                >
                  <IconButton label={`New session in ${project.name}`} class="size-6" onClick={() => navigate("/new-session")}>
                    <SquarePen size={14} />
                  </IconButton>
                </div>
              </div>
            );
          }}
        </For>
      </div>

      <UtilityLinks class="mb-8 mt-4 hidden shrink-0 lg:flex" />
    </aside>
  );
}

/** Settings and Help; a column at the foot of the rail, a row below the list on medium screens. */
export function UtilityLinks(props: { class?: string }) {
  const navigate = useNavigate();
  return (
    <div class={cn("min-w-0 flex-row justify-between gap-1 lg:flex-col lg:justify-start lg:pe-3", props.class)}>
      <button type="button" data-nav="/settings/general" class={cn(ROW, "w-auto text-fg-faint lg:w-full")} onClick={() => navigate("/settings/general")}>
        <Settings size={16} class="shrink-0 text-icon-muted" />
        <span class={LABEL}>Settings</span>
      </button>
      <button type="button" disabled title="Help link not configured" class={cn(ROW, "w-auto text-fg-faint lg:w-full")}>
        <CircleHelp size={16} class="shrink-0 text-icon-muted" />
        <span class={LABEL}>Help</span>
      </button>
    </div>
  );
}
