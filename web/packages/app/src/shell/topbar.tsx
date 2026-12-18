import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Logo,
  SidebarTrigger,
  useTheme,
  type Preference,
} from "@bellucode/ui";
import { For } from "solid-js";
import { useEvents } from "../events/provider";
import { StreamBadge } from "./stream-badge";

const THEMES: { value: Preference; label: string }[] = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
];

/** Top bar: sidebar trigger, logo, app name and stream badge, plus the theme menu. */
export function Topbar() {
  const events = useEvents();
  const theme = useTheme();
  return (
    <header class="flex h-12 shrink-0 items-center justify-between border-b border-border px-3">
      <div class="flex items-center gap-2">
        <SidebarTrigger />
        <Logo />
        <span class="text-sm font-semibold">Bellu Code</span>
        <StreamBadge status={events.status()} />
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger as={Button} variant="ghost" size="sm" aria-label="Theme">
          Theme
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <For each={THEMES}>
            {(t) => (
              <DropdownMenuItem
                data-theme-option={t.value}
                aria-current={theme.preference() === t.value ? "true" : undefined}
                onSelect={() => theme.setPreference(t.value)}
              >
                {t.label}
              </DropdownMenuItem>
            )}
          </For>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  );
}
