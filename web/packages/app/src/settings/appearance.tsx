import { cn, useTheme, type Preference } from "@bellucode/ui";
import { For } from "solid-js";
import { SettingsGroup, SettingsPage, SettingsRow } from "./ui";

const THEMES: readonly { id: Preference; label: string }[] = [
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
  { id: "system", label: "System" },
];

/** Appearance: the colour theme, stored in this browser. */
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
    </SettingsPage>
  );
}
