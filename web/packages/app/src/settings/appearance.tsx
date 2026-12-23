import { cn, Switch, useTheme, type Preference } from "@bellucode/ui";
import { For, Show } from "solid-js";
import {
  applyPreset,
  BACKGROUND_ACTIVITY,
  CATEGORIES,
  DETAIL_CATEGORIES,
  DETAILS,
  detectPreset,
  PLACEMENTS,
  PRESETS,
  setDetails,
  setPlacement,
  TIMELINE_WIDTHS,
  timelineSettings,
  updateTimelineSettings,
  type BackgroundActivity,
  type Category,
  type DetailCategory,
  type Details,
  type Placement,
  type PresetId,
  type TimelineWidth,
} from "../session/logic/timeline-settings";
import { SettingsGroup, SettingsPage, SettingsRow } from "./ui";

const THEMES: readonly { id: Preference; label: string }[] = [
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
  { id: "system", label: "System" },
];

const PRESET_ITEMS: readonly { id: PresetId; label: string }[] = PRESETS.map((p) => ({ id: p.id, label: p.label }));
const CATEGORY_LABELS: Record<Category, { title: string; description: string }> = {
  shell: { title: "Shell", description: "Commands the agent runs." },
  edit: { title: "Edits", description: "File writes and patches." },
  thinking: { title: "Thinking", description: "The model's reasoning. Only models with reasoning turned on send it." },
  subagents: { title: "Subagents", description: "Tasks handed to other agents." },
  notices: { title: "Notices", description: "Compaction and background results." },
  tools: { title: "Other tools", description: "Reads, searches, MCP and other tools." },
  commentary: { title: "Commentary", description: "Assistant text written between tool calls." },
};
const PLACEMENT_LABELS: Record<Placement, string> = { separate: "Separate", grouped: "Grouped", hidden: "Hidden" };
const DETAILS_LABELS: Record<Details, string> = { expanded: "Expanded", collapsed: "Collapsed" };
const BACKGROUND_LABELS: Record<BackgroundActivity, string> = { off: "Off", left: "Left", center: "Center", right: "Right" };
const WIDTH_LABELS: Record<TimelineWidth, string> = { focused: "Focused", comfortable: "Comfortable", wide: "Wide" };
function items<T extends string>(ids: readonly T[], labels: Record<T, string>): readonly { id: T; label: string }[] {
  return ids.map((id) => ({ id, label: labels[id] }));
}
const PLACEMENT_ITEMS = items(PLACEMENTS, PLACEMENT_LABELS);
const DETAILS_ITEMS = items(DETAILS, DETAILS_LABELS);
const BACKGROUND_ITEMS = items(BACKGROUND_ACTIVITY, BACKGROUND_LABELS);
const WIDTH_ITEMS = items(TIMELINE_WIDTHS, WIDTH_LABELS);
function isDetailCategory(c: Category): c is DetailCategory {
  return (DETAIL_CATEGORIES as readonly Category[]).includes(c);
}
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
/** One category row: its Placement and, for shell, edit and thinking, its Details. */
function CategoryRow(props: { category: Category }) {
  const label = () => CATEGORY_LABELS[props.category];
  const placement = () => timelineSettings().detail[props.category].placement;
  const details = (c: DetailCategory) => timelineSettings().detail[c].details;
  return (
    <SettingsRow
      id={`timeline-${props.category}`}
      title={label().title}
      description={label().description}
      control={
        <div class="flex items-center gap-2">
          <Show when={isDetailCategory(props.category) ? (props.category as DetailCategory) : undefined}>
            {(c) => (
              <Segmented
                label={`${label().title} details`}
                attr="data-details-choice"
                items={DETAILS_ITEMS}
                value={details(c())}
                disabled={placement() === "hidden"}
                onPick={(d) => updateTimelineSettings((s) => setDetails(s, c(), d))}
              />
            )}
          </Show>
          <Segmented
            label={`${label().title} placement`}
            attr="data-placement-choice"
            items={PLACEMENT_ITEMS}
            value={placement()}
            onPick={(p) => updateTimelineSettings((s) => setPlacement(s, props.category, p))}
          />
        </div>
      }
    />
  );
}
/** Appearance: the colour theme and timeline display, stored in this browser. */
export function AppearancePage() {
  const theme = useTheme();
  const preset = () => detectPreset(timelineSettings().detail);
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
          id="timeline-preset"
          title="Detail"
          description="How much agent activity the timeline shows. Changing a category below makes it Custom."
          control={
            <div class="flex items-center gap-2">
              <Show when={preset() === "custom"}>
                <span data-preset-custom class="text-[12px] leading-4 text-muted-foreground">
                  Custom
                </span>
              </Show>
              <Segmented
                label="Timeline preset"
                attr="data-preset-choice"
                items={PRESET_ITEMS}
                value={preset() === "custom" ? undefined : (preset() as PresetId)}
                onPick={(p) => updateTimelineSettings((s) => applyPreset(s, p))}
              />
            </div>
          }
        />
        <For each={CATEGORIES}>{(c) => <CategoryRow category={c} />}</For>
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
