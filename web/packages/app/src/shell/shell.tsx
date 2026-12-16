import { Icon } from "@bellucode/ui";
import type { ParentProps } from "solid-js";
import { useEvents } from "../events/provider";
import { Nav } from "./nav";

function Titlebar() {
  const events = useEvents();
  return (
    <header data-titlebar>
      <Icon name="shield" size={18} />
      <strong>Bellu Code</strong>
      <span data-stream-status={events.status()}>{events.status()}</span>
    </header>
  );
}

/** Root layout: titlebar, sidebar navigation and the routed screen. */
export function Shell(props: ParentProps) {
  return (
    <div data-shell style={{ display: "flex", "flex-direction": "column", height: "100vh" }}>
      <Titlebar />
      <div style={{ display: "flex", flex: "1", "min-height": "0" }}>
        <aside data-sidebar>
          <Nav />
        </aside>
        <main style={{ flex: "1", overflow: "auto" }}>{props.children}</main>
      </div>
    </div>
  );
}
