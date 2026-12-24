import { cn, Switch, useTheme, type Preference } from "@bellucode/ui";
import { For } from "solid-js";
import {
  BACKGROUND_ACTIVITY,
  GROUPING,
  THINKING,
  TIMELINE_WIDTHS,
  timelineSettings,
  updateTimelineSettings,
  VERBOSITY,
  type BackgroundActivity,
  type Grouping,
  type Thinking,
  type TimelineWidth,
  type Verbosity,
} from "../session/logic/timeline-settings";
import { SettingsGroup, SettingsPage, SettingsRow } from "./ui";

const THEMES: readonly { id: Preference; label: string }[] = [
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
  { id: "system", label: "System" },
];

const THINKING_LABELS: Record<Thinking, string> = { hide: "Hide", show: "Show" };
const GROUPING_LABELS: Record<Grouping, string> = { none: "None", auto: "Auto" };
const VERBOSITY_LABELS: Record<Verbosity, string> = { low: "Low", medium: "Medium", high: "High" };
const BACKGROUND_LABELS: Record<BackgroundActivity, string> = { off: "Off", left: "Left", center: "Center", right: "Right" };
const WIDTH_LABELS: Record<TimelineWidth, string> = { focused: "Focused", comfortable: "Comfortable", wide: "Wide" };
function items<T extends string>(ids: readonly T[], labels: Record<T, string>): readonly { id: T; label: string }[] {
  return ids.map((id) => ({ id, label: labels[id] }));
}
const THINKING_ITEMS = items(THINKING, THINKING_LABELS);
const GROUPING_ITEMS = items(GROUPING, GROUPING_LABELS);
const VERBOSITY_ITEMS = items(VERBOSITY, VERBOSITY_LABELS);
const BACKGROUND_ITEMS = items(BACKGROUND_ACTIVITY, BACKGROUND_LABELS);
const WIDTH_ITEMS = items(TIMELINE_WIDTHS, WIDTH_LABELS);
/** Segmented control shared by the rows of this page. `value` undefined selects nothing. */
function Segmented<T extends string>(props: {
  label: string;
  items: readonly { id: T; label: string }[];
  value: T | undefined;
  onPick: (id: T) => void;
  attr: string;
  disabled?: boolean;
}) {
  return (
    <div
      role="group"
      aria-label={props.label}
      aria-disabled={props.disabled ? "true" : undefined}
      class={cn("inline-flex rounded-md border border-hairline bg-background p-0.5", props.disabled && "opacity-50")}
    >
      <For each={props.items}>
        {(item) => (
          <button
            type="button"
            {...{ [props.attr]: item.id }}
            aria-pressed={props.value === item.id}
            disabled={props.disabled}
            onClick={() => props.onPick(item.id)}
            class={cn(
              "h-6 rounded-sm px-2.5 text-[12px] leading-4 transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed",
              props.value === item.id ? "bg-layer-3 text-foreground" : "text-muted-foreground enabled:hover:text-foreground",
            )}
          >
            {item.label}
          </button>
        )}
      </For>
    </div>
  );
}
/** Appearance: the colour theme and timeline display, stored in this browser. */
export function AppearancePage() {
  const theme = useTheme();
  return (
    <SettingsPage id="appearance" title="Appearance">
      <SettingsGroup>
        <SettingsRow
          id="theme"
          title="Theme"
          description="System follows your operating system."
          control={
            <div role="group" aria-label="Theme" class="inline-flex rounded-md border border-hairline bg-background p-0.5">
              <For each={THEMES}>
                {(item) => (
                  <button
                    type="button"
                    data-theme-choice={item.id}
                    aria-pressed={theme.preference() === item.id}
                    onClick={() => theme.setPreference(item.id)}
                    class={cn(
                      "h-6 rounded-sm px-2.5 text-[12px] leading-4 transition-colors duration-120 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      theme.preference() === item.id ? "bg-layer-3 text-foreground" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {item.label}
                  </button>
                )}
              </For>
            </div>
          }
        />
      </SettingsGroup>
      <SettingsGroup label="Timeline">
        <SettingsRow
          id="timeline-thinking"
          title="Thinking"
          description="Whether model thinking is shown in the chat"
          control={
            <Segmented
              label="Thinking"
              attr="data-thinking-choice"
              items={THINKING_ITEMS}
              value={timelineSettings().thinking}
              onPick={(v) => updateTimelineSettings((s) => ({ ...s, thinking: v }))}
            />
          }
        />
        <SettingsRow
          id="timeline-grouping"
          title="Tool grouping"
          description="Whether consecutive reads and searches are grouped"
          control={
            <Segmented
              label="Tool grouping"
              attr="data-grouping-choice"
              items={GROUPING_ITEMS}
              value={timelineSettings().grouping}
              onPick={(v) => updateTimelineSettings((s) => ({ ...s, grouping: v }))}
            />
          }
        />
        <SettingsRow
          id="timeline-verbosity"
          title="Verbosity"
          description="How much tool activity is shown in the chat"
          control={
            <Segmented
              label="Verbosity"
              attr="data-verbosity-choice"
              items={VERBOSITY_ITEMS}
              value={timelineSettings().verbosity}
              onPick={(v) => updateTimelineSettings((s) => ({ ...s, verbosity: v }))}
            />
          }
        />
        <SettingsRow
          id="timeline-turn-diffs"
          title="Changed files per turn"
          description="Show the files each turn changed after its last row."
          control={
            <Switch
              aria-label="Changed files per turn"
              checked={timelineSettings().showTurnDiffs}
              onChange={(on) => updateTimelineSettings((s) => ({ ...s, showTurnDiffs: on }))}
            />
          }
        />
        <SettingsRow
          id="timeline-background"
          title="Background activity"
          description="Where running background shells and subagents show around the composer."
          control={
            <Segmented
              label="Background activity"
              attr="data-background-choice"
              items={BACKGROUND_ITEMS}
              value={timelineSettings().backgroundActivity}
              onPick={(v) => updateTimelineSettings((s) => ({ ...s, backgroundActivity: v }))}
            />
          }
        />
        <SettingsRow
          id="timeline-width"
          title="Timeline width"
          description="Maximum width of the timeline and composer column."
          control={
            <Segmented
              label="Timeline width"
              attr="data-width-choice"
              items={WIDTH_ITEMS}
              value={timelineSettings().timelineWidth}
              onPick={(v) => updateTimelineSettings((s) => ({ ...s, timelineWidth: v }))}
            />
          }
        />
      </SettingsGroup>
    </SettingsPage>
  );
}
