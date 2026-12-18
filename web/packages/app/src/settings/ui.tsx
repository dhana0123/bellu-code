import { cn, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@bellucode/ui";
import { Check, ChevronDown } from "lucide-solid";
import { For, Show, type JSX, type ParentProps } from "solid-js";

/** A settings page: title, optional description, then its groups. */
export function SettingsPage(props: ParentProps<{ id: string; title: string; description?: string }>) {
  return (
    <section data-page={props.id} aria-label={props.title} class="flex flex-col gap-6">
      <header class="flex flex-col gap-1">
        <h1 class="text-[18px] leading-6 font-semibold text-foreground">{props.title}</h1>
        <Show when={props.description}>
          <p class="text-[13px] leading-5 text-muted-foreground">{props.description}</p>
        </Show>
      </header>
      {props.children}
    </section>
  );
}

/** A labelled card of rows separated by hairlines. */
export function SettingsGroup(props: ParentProps<{ label?: string; class?: string }>) {
  return (
    <div data-settings-group={props.label} class={cn("flex flex-col gap-2", props.class)}>
      <Show when={props.label}>
        <h2 class="px-0.5 text-[12px] leading-4 font-medium text-muted-foreground">{props.label}</h2>
      </Show>
      <div class="flex flex-col divide-y divide-hairline overflow-hidden rounded-lg border border-hairline bg-layer-1">{props.children}</div>
    </div>
  );
}

/** One setting: title and description on the left, its control on the right. */
export function SettingsRow(props: { title: string; description?: JSX.Element; control?: JSX.Element; id?: string; children?: JSX.Element }) {
  const labelId = () => (props.id ? `setting-${props.id}` : undefined);
  return (
    <div data-setting={props.id} class="flex min-h-[52px] items-center gap-4 px-4 py-2.5">
      <div class="flex min-w-0 flex-1 flex-col gap-0.5">
        <span id={labelId()} class="text-[13px] leading-5 font-medium text-foreground">
          {props.title}
        </span>
        <Show when={props.description}>
          <span class="text-[12px] leading-4 text-muted-foreground">{props.description}</span>
        </Show>
        {props.children}
      </div>
      <Show when={props.control}>
        <div class="flex shrink-0 items-center">{props.control}</div>
      </Show>
    </div>
  );
}

export interface SelectOption {
  value: string;
  label: string;
  detail?: string;
}

/** A compact select: a bordered chip showing the current label that opens a menu. */
export function SettingSelect(props: { value: string; options: readonly SelectOption[]; onChange: (value: string) => void; label: string; disabled?: boolean }) {
  const current = () => props.options.find((o) => o.value === props.value)?.label ?? props.value;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={props.label}
        data-select={props.label}
        disabled={props.disabled}
        class={cn(
          "inline-flex h-7 max-w-[240px] items-center gap-1.5 rounded-md border border-hairline bg-background px-2.5 text-[12px] leading-4 text-foreground",
          "transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50",
        )}
      >
        <span class="truncate">{current()}</span>
        <ChevronDown size={12} class="shrink-0 text-icon-muted" />
      </DropdownMenuTrigger>
      <DropdownMenuContent class="max-h-80 min-w-48 overflow-y-auto">
        <For each={props.options}>
          {(o) => (
            <DropdownMenuItem data-option={o.value} class="gap-2 text-[13px]" onSelect={() => props.onChange(o.value)}>
              <span class="flex min-w-0 flex-1 flex-col">
                <span class="truncate">{o.label}</span>
                <Show when={o.detail}>
                  <span class="truncate text-[11px] text-muted-foreground">{o.detail}</span>
                </Show>
              </span>
              <Show when={o.value === props.value}>
                <Check size={13} class="text-primary" />
              </Show>
            </DropdownMenuItem>
          )}
        </For>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
