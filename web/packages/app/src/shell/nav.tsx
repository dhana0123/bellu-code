import type { SessionInfo } from "@bellucode/client";
import { ScrollArea, SidebarGroup, SidebarItem, type IconName } from "@bellucode/ui";
import { useLocation } from "@solidjs/router";
import { FilePlus2, FolderGit2, House, MessageSquare, Package, ScanSearch, Settings, ShieldAlert } from "lucide-solid";
import { For, Show, type Component } from "solid-js";

export interface NavItem {
  path: string;
  label: string;
  icon: IconName;
  /** Match only the exact path (used for "/"). */
  end?: boolean;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { path: "/", label: "Home", icon: "workspace", end: true },
  { path: "/new-session", label: "New session", icon: "new-session" },
];

// Same labels and order as the Reference_Repo security navigation (built pages only).
export const SECURITY_NAV_ITEMS: readonly NavItem[] = [
  { path: "/security/findings", label: "Findings", icon: "security-findings" },
  { path: "/security/bom", label: "BOM", icon: "security-sbom" },
  { path: "/security/scanners", label: "Scanners", icon: "security-scanners" },
];

export const SETTINGS_NAV_ITEM: NavItem = { path: "/settings/general", label: "Settings", icon: "settings-gear" };

const ICONS: Record<string, Component<{ size?: number }>> = {
  "/": House,
  "/new-session": FilePlus2,
  "/security/findings": ShieldAlert,
  "/security/bom": Package,
  "/security/scanners": ScanSearch,
  "/settings/general": Settings,
};
export function sessionPath(id: string): string {
  return `/session/${id}`;
}
function NavLinks(props: { items: readonly NavItem[] }) {
  const location = useLocation();
  const active = (item: NavItem) => {
    if (item.end) return location.pathname === item.path;
    const base = item.path.startsWith("/settings") ? "/settings" : item.path;
    return location.pathname === base || location.pathname.startsWith(`${base}/`);
  };
  return (
    <For each={props.items}>
      {(item) => {
        const Glyph = ICONS[item.path] ?? FolderGit2;
        return (
          <div data-nav={item.path} class="contents">
            <SidebarItem href={item.path} label={item.label} active={active(item)} icon={<Glyph size={16} />} />
          </div>
        );
      }}
    </For>
  );
}
/** Sidebar content: nav groups, the session list and Settings at the bottom. */
export function Nav(props: { sessions?: readonly SessionInfo[] }) {
  const location = useLocation();
  return (
    <>
      <SidebarGroup label="Main">
        <NavLinks items={NAV_ITEMS} />
      </SidebarGroup>
      <SidebarGroup label="Security">
        <NavLinks items={SECURITY_NAV_ITEMS} />
      </SidebarGroup>
      <ScrollArea class="min-h-0 flex-1" tabIndex={-1}>
        <Show when={(props.sessions?.length ?? 0) > 0}>
          <SidebarGroup label="Sessions">
            <For each={props.sessions}>
              {(s) => (
                <div data-nav={sessionPath(s.id)} class="contents">
                  <SidebarItem
                    href={sessionPath(s.id)}
                    label={s.title || "Untitled"}
                    active={location.pathname === sessionPath(s.id)}
                    icon={<MessageSquare size={16} />}
                  />
                </div>
              )}
            </For>
          </SidebarGroup>
        </Show>
      </ScrollArea>
      <SidebarGroup>
        <NavLinks items={[SETTINGS_NAV_ITEM]} />
      </SidebarGroup>
    </>
  );
}
