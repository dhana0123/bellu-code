import { For, Show } from "solid-js";
import { Button, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@bellucode/ui";
import { ChevronDown } from "lucide-solid";
import { ProjectIcon } from "../projects/project-icon";
import { resolveSelection, type ProjectOption } from "./project-options";

/** Picks the project the findings list is limited to by setting the `asset` filter. */
export function ProjectSwitcher(props: {
  asset: string;
  options: readonly ProjectOption[];
  /** Number of findings listed; shown after the label as `All (16)`. */
  count?: number;
  onSelect: (asset: string) => void;
}) {
  const selection = () => resolveSelection(props.asset, props.options);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        as={Button}
        size="sm"
        variant="outline"
        data-slot="project-switcher"
        class="h-7 gap-1.5 px-2 text-[12px]"
        aria-label={`${selection().label}, project`}
      >
        {(() => {
          const s = selection();
          return s.kind === "project" ? (
            <ProjectIcon hue={s.option.hue} name={s.option.name} size={16} class="shrink-0" />
          ) : null;
        })()}
        <span class="truncate">{selection().label}</span>
        <Show when={props.count !== undefined}>
          <span data-slot="count" class="tabular-nums text-muted-foreground">
            ({props.count})
          </span>
        </Show>
        <ChevronDown size={13} class="text-icon-muted" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem onSelect={() => props.onSelect("")}>All projects</DropdownMenuItem>
        <For each={props.options}>
          {(option) => (
            <DropdownMenuItem
              disabled={option.disabled}
              data-project={option.key}
              onSelect={() => option.assetId && props.onSelect(option.assetId)}
            >
              <ProjectIcon hue={option.hue} name={option.name} size={16} class="shrink-0" />
              <span class="truncate">{option.name}</span>
              <Show when={option.hint}>
                <span class="ml-auto text-xs text-muted-foreground">{option.hint}</span>
              </Show>
            </DropdownMenuItem>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
