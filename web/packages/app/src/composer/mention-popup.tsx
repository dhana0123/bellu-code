import type { CommandInfo } from "@bellucode/client";
import { cn, IconTile } from "@bellucode/ui";
import { Cable, Puzzle, Sparkles, SquareTerminal } from "lucide-solid";
import { createMemo, For, Match, Show, Switch } from "solid-js";
import { groupTargets, type MentionTarget } from "./logic/mention";
import { filterCommands } from "./logic/slash";

/** One row of the popup. Rows arrive ordered by group; consecutive rows with the same group share a heading. */
export interface PopupOption {
  group: string;
  label: string;
  /** Short tag after the label, e.g. a command source */
  badge?: string;
  /** Muted text after the label: an argument hint or a description */
  hint?: string;
  /** Icon of a `/` row */
  icon?: CommandKind;
  target?: MentionTarget;
  command?: CommandInfo;
}
/** What a slash command runs: a prompt template, a skill, a plugin's skill or an MCP prompt. */
export type CommandKind = "command" | "skill" | "plugin" | "mcp";
export function commandKind(c: Pick<CommandInfo, "source" | "plugin">): CommandKind {
  if (c.source === "mcp") return "mcp";
  if (c.source === "skill") return c.plugin ? "plugin" : "skill";
  return "command";
}
const KIND_ORDER: CommandKind[] = ["command", "skill", "plugin", "mcp"];
/** Heading of the group a command is listed under. */
export function commandGroup(c: Pick<CommandInfo, "name" | "source" | "plugin">): string {
  switch (commandKind(c)) {
    case "skill":
      return "Skills";
    case "plugin":
      return `Plugin · ${c.plugin}`;
    case "mcp":
      return `MCP · ${c.name.split(":")[0]}`;
    default:
      return "Commands";
  }
}

/** Rows for the `@` popup: Files, Sessions, Agents, then one group per MCP server. */
export function mentionOptions(targets: MentionTarget[]): PopupOption[] {
  return groupTargets(targets).flatMap((g) =>
    g.items.map((target) => ({
      group: g.title,
      label: target.label,
      hint: target.kind === "file" ? target.value : target.kind === "session" ? target.value : undefined,
      target,
    })),
  );
}

/**
 * Rows for the `/` popup: commands whose name starts with the query, grouped as
 * Commands, Skills, one group per plugin, then one per MCP server. Order within a group is kept.
 */
export function commandOptions(commands: CommandInfo[], query: string): PopupOption[] {
  const rows = filterCommands(commands, query).map((command) => ({
    group: commandGroup(command),
    icon: commandKind(command),
    label: command.name,
    badge: command.hint,
    hint: command.description,
    command,
  }));
  const rank = (o: PopupOption) => KIND_ORDER.indexOf(o.icon ?? "command");
  return rows
    .map((row, i) => ({ row, i }))
    .sort((a, b) => rank(a.row) - rank(b.row) || a.row.group.localeCompare(b.row.group) || a.i - b.i)
    .map(({ row }) => row);
}

function CommandIcon(props: { kind: CommandKind }) {
  return (
    <Switch>
      <Match when={props.kind === "skill"}>
        <IconTile hue="grey">
          <Sparkles size={12} />
        </IconTile>
      </Match>
      <Match when={props.kind === "plugin"}>
        <IconTile hue="grey">
          <Puzzle size={12} />
        </IconTile>
      </Match>
      <Match when={props.kind === "mcp"}>
        <IconTile hue="grey">
          <Cable size={12} />
        </IconTile>
      </Match>
      <Match when={props.kind === "command"}>
        <IconTile hue="grey">
          <SquareTerminal size={12} />
        </IconTile>
      </Match>
    </Switch>
  );
}

export interface MentionPopupProps {
  /** Id prefix; option `i` has the id `<id>-option-<i>` */
  id: string;
  options: PopupOption[];
  active: number;
  /** One text line per source that failed to load */
  errors: string[];
  loading?: boolean;
  onPick: (index: number) => void;
  onHover?: (index: number) => void;
}

export const optionId = (id: string, index: number) => `${id}-option-${index}`;

/** Listbox shown above the prompt box. Focus stays in the text area; it points here with aria-activedescendant. */
export function MentionPopup(props: MentionPopupProps) {
  const groups = createMemo(() => {
    const out: { title: string; rows: { option: PopupOption; index: number }[] }[] = [];
    props.options.forEach((option, index) => {
      const last = out[out.length - 1];
      if (last && last.title === option.group) last.rows.push({ option, index });
      else out.push({ title: option.group, rows: [{ option, index }] });
    });
    return out;
  });
  return (
    <div
      data-component="mention-popup"
      class="absolute inset-x-0 bottom-full z-50 mb-2 max-h-80 overflow-y-auto rounded-lg border border-hairline bg-layer-2 p-1 shadow-float"
    >
      <div id={props.id} role="listbox" aria-label="Suggestions">
        <For each={groups()}>
          {(group, g) => (
            <div role="group" aria-label={group.title}>
              <Show when={g() > 0}>
                <div aria-hidden="true" class="mx-2 my-1 h-px bg-hairline" />
              </Show>
              <div aria-hidden="true" class="px-2 pt-1.5 pb-1 text-[11px] leading-4 text-muted-foreground">
                {group.title}
              </div>
              <For each={group.rows}>
                {(row) => (
                  <div
                    id={optionId(props.id, row.index)}
                    role="option"
                    aria-selected={row.index === props.active}
                    data-active={row.index === props.active ? "" : undefined}
                    // Keep focus in the text area.
                    onMouseDown={(e) => e.preventDefault()}
                    onMouseMove={() => props.onHover?.(row.index)}
                    onClick={() => props.onPick(row.index)}
                    class={cn(
                      "flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-[13px] leading-5 text-foreground",
                      row.index === props.active && "bg-hover",
                    )}
                  >
                    <Show when={row.option.icon}>{(kind) => <CommandIcon kind={kind()} />}</Show>
                    <span class={cn("shrink-0", row.option.icon && "font-medium")}>{row.option.label}</span>
                    <Show when={row.option.hint}>
                      <span class="min-w-0 flex-1 truncate text-[12px] text-muted-foreground">{row.option.hint}</span>
                    </Show>
                    <Show when={row.option.badge}>
                      <span class="ms-auto shrink-0 font-mono text-[11px] leading-4 text-muted-foreground">{row.option.badge}</span>
                    </Show>
                  </div>
                )}
              </For>
            </div>
          )}
        </For>
      </div>
      <Show when={props.loading && props.options.length === 0 && props.errors.length === 0}>
        <div class="px-2 py-1.5 text-[12px] text-muted-foreground">Loading…</div>
      </Show>
      <For each={props.errors}>
        {(message) => (
          <div role="status" data-popup-error class="px-2 py-1.5 text-[12px] text-destructive">
            {message}
          </div>
        )}
      </For>
    </div>
  );
}
