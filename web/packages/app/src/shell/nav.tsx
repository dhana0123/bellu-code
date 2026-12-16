import { Icon, type IconName } from "@bellucode/ui";
import { A } from "@solidjs/router";
import { For } from "solid-js";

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

function NavLinks(props: { items: readonly NavItem[] }) {
  return (
    <For each={props.items}>
      {(item) => (
        <A href={item.path} end={item.end} activeClass="active" data-nav={item.path}>
          <Icon name={item.icon} size={16} />
          <span>{item.label}</span>
        </A>
      )}
    </For>
  );
}

export function Nav() {
  return (
    <nav aria-label="Main">
      <NavLinks items={NAV_ITEMS} />
      <h2>Security</h2>
      <NavLinks items={SECURITY_NAV_ITEMS} />
      <NavLinks items={[SETTINGS_NAV_ITEM]} />
    </nav>
  );
}
