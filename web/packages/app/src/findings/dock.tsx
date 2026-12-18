import { createEffect, createSignal, on, Show } from "solid-js";
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "@bellucode/ui";
import { FileTab, findingLocation } from "./file-tab";
import { FindingTab } from "./finding-tab";
import type { Finding } from "./store";
export type DockTabId = "finding" | "file";
/**
 * Right dock of the Findings screen, shown by `ListDock` for the selected finding. It has a finding tab
 * and a file tab; selecting another finding returns to the finding tab.
 */
export function FindingsDock(props: { finding: Finding | undefined }) {
  const [tab, setTab] = createSignal<DockTabId>("finding");
  createEffect(on(() => props.finding?.id, () => setTab("finding"), { defer: true }));
  return (
    <Show
      when={props.finding}
      fallback={
        <p data-component="findings-dock" class="p-4 text-sm text-muted-foreground">
          Finding not found. It may no longer match the filters.
        </p>
      }
    >
      {(finding) => (
        <div data-component="findings-dock">
          <TabsRoot value={tab()} onChange={(id) => setTab(id as DockTabId)} aria-label="Finding details" class="gap-0">
            <TabsList class="m-4 mb-0 self-start">
              <TabsTrigger value="finding">Finding</TabsTrigger>
              <TabsTrigger value="file">File</TabsTrigger>
            </TabsList>
            <TabsContent value="finding">
              <FindingTab finding={finding()} onOpenFile={() => setTab("file")} />
            </TabsContent>
            <TabsContent value="file">
              <FileTab location={findingLocation(finding())} />
            </TabsContent>
          </TabsRoot>
        </div>
      )}
    </Show>
  );
}
