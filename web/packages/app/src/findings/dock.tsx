import { createEffect, createSignal, on, Show } from "solid-js";
import { Tabs, type TabItem } from "@bellucode/ui";
import { FileTab } from "./file-tab";
import { findingLocation } from "./file-tab";
import { FindingTab } from "./finding-tab";
import type { Finding } from "./store";

export type DockTabId = "finding" | "file";

const TABS: readonly TabItem[] = [
  { id: "finding", label: "Finding" },
  { id: "file", label: "File" },
];

/**
 * Right dock of the Findings screen, shown by `ListDock` for the selected finding. It has a finding tab
 * and a file tab; selecting another finding returns to the finding tab.
 */
export function FindingsDock(props: { finding: Finding | undefined }) {
  const [tab, setTab] = createSignal<DockTabId>("finding");
  createEffect(on(() => props.finding?.id, () => setTab("finding"), { defer: true }));
  return (
    <Show when={props.finding} fallback={<p data-component="findings-dock">Finding not found. It may no longer match the filters.</p>}>
      {(finding) => (
        <div data-component="findings-dock">
          <Tabs tabs={TABS} value={tab()} onChange={(id) => setTab(id as DockTabId)} aria-label="Finding details">
            <Show
              when={tab() === "finding"}
              fallback={<FileTab location={findingLocation(finding())} />}
            >
              <FindingTab finding={finding()} onOpenFile={() => setTab("file")} />
            </Show>
          </Tabs>
        </div>
      )}
    </Show>
  );
}
