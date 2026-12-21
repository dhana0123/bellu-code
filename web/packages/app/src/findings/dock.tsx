import { createEffect, createMemo, createSignal, on, Show } from "solid-js";
import { RequestError, type FindingDetail, type FindingsApi } from "@bellucode/client";
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "@bellucode/ui";
import { FileTab } from "./file-tab";
import { useFixEnv } from "./fix-env";
import { launchFix, type FixEnv } from "./fix-launcher";
import { FindingTab } from "./finding-tab";
import { defaultFindingsApi } from "./location";
import type { Finding } from "./store";
export type DockTabId = "finding" | "file";
type Fallback = { id: string; state: "loading" } | { id: string; state: "found"; finding: Finding } | { id: string; state: "missing" } | { id: string; state: "failed"; message: string };
/**
 * Right dock of the Findings screen, shown by `ListDock` for the selected id. It has a finding tab
 * and a file tab; selecting another finding returns to the finding tab. When the id matches no loaded
 * row (and none was seen for it), the finding is requested by id.
 */
export function FindingsDock(props: {
  id: string;
  finding: Finding | undefined;
  api?: FindingsApi;
  onSaved?: (updated: FindingDetail) => void;
  /** Where Fix starts its session; the app's own by default. */
  fix?: FixEnv;
  /**
   * Opens the finding's file elsewhere, such as a tab of the shell dock. When set, the dock shows only the finding
   * and its file link calls this; otherwise the dock has its own Finding and File tabs.
   */
  openFile?: (finding: Finding) => void;
  /** Changes when the finding changed on the server; the details and history reload without a loading state. */
  reloadKey?: number;
}) {
  const fixEnv = props.fix ?? useFixEnv();
  const [fixing, setFixing] = createSignal(false);
  // The full record the finding tab loaded (for its details); kept only for the id it belongs to.
  const [loaded, setLoaded] = createSignal<FindingDetail | undefined>();
  const [tab, setTab] = createSignal<DockTabId>("finding");
  const [known, setKnown] = createSignal<Finding | undefined>();
  const [fallback, setFallback] = createSignal<Fallback | undefined>();
  let api: FindingsApi | undefined;
  createEffect(on(() => props.id, () => setTab("finding"), { defer: true }));
  const fix = async (finding: Finding) => {
    if (fixing()) return;
    setFixing(true);
    try {
      const record = loaded();
      await launchFix(fixEnv, finding, record?.id === finding.id ? record.details : undefined);
    } finally {
      setFixing(false);
    }
  };
  // Keep the last row seen for this id, so the open drawer survives its row leaving the list (status filter).
  createEffect(() => {
    const row = props.finding;
    if (row) setKnown(row);
  });
  const current = (): Finding | undefined => {
    const row = props.finding;
    if (row) return row;
    const seen = known();
    if (seen?.id === props.id) return seen;
    const loaded = fallback();
    return loaded?.id === props.id && loaded.state === "found" ? loaded.finding : undefined;
  };
  // The id to request, or "" when a row (or a remembered one) is available. A memo avoids reruns on row refreshes.
  const needsFetch = createMemo(() => (props.finding === undefined && known()?.id !== props.id ? props.id : ""));
  createEffect(
    on(
      needsFetch,
      (id) => {
        if (!id) return;
        setFallback({ id, state: "loading" });
        (props.api ?? (api ??= defaultFindingsApi()))
          .get(id)
          .then((finding) => setFallback((f) => (f?.id === id ? { id, state: "found", finding: finding as unknown as Finding } : f)))
          .catch((error: unknown) =>
            setFallback((f) =>
              f?.id !== id
                ? f
                : error instanceof RequestError && error.status === 404
                  ? { id, state: "missing" }
                  : { id, state: "failed", message: error instanceof Error ? error.message : "Could not load the finding." },
            ),
          );
      },
    ),
  );
  const note = () => {
    const f = fallback();
    if (f?.id !== props.id) return "Loading finding…";
    if (f.state === "missing") return "Finding not found";
    if (f.state === "failed") return f.message;
    return "Loading finding…";
  };
  return (
    <Show
      when={current()}
      fallback={
        <p data-component="findings-dock" class="p-4 text-sm text-muted-foreground">
          {note()}
        </p>
      }
    >
      {(finding) => (
        <div data-component="findings-dock" class="flex min-h-full flex-col">
          <Show
            when={props.openFile}
            fallback={
              <TabsRoot value={tab()} onChange={(id) => setTab(id as DockTabId)} aria-label="Finding details" class="gap-0">
                <TabsList class="m-4 mb-0 self-start">
                  <TabsTrigger value="finding">Finding</TabsTrigger>
                  <TabsTrigger value="file">File</TabsTrigger>
                </TabsList>
                <TabsContent value="finding">
                  <FindingTab
                    finding={finding()}
                    api={props.api}
                    reloadKey={props.reloadKey}
                    onLoaded={setLoaded}
                    onSaved={(updated) => {
                      setLoaded(updated);
                      props.onSaved?.(updated);
                    }}
                    onOpenFile={() => setTab("file")}
                    onFix={() => void fix(finding())}
                    fixing={fixing()}
                    fixEnv={fixEnv}
                  />
                </TabsContent>
                <TabsContent value="file" class="h-[60vh]">
                  <FileTab id={props.id} finding={finding()} api={props.api} />
                </TabsContent>
              </TabsRoot>
            }
          >
            {(open) => (
              <FindingTab
                finding={finding()}
                api={props.api}
                reloadKey={props.reloadKey}
                onLoaded={setLoaded}
                onSaved={(updated) => {
                  setLoaded(updated);
                  props.onSaved?.(updated);
                }}
                onOpenFile={() => open()(finding())}
                onFix={() => void fix(finding())}
                fixing={fixing()}
                    fixEnv={fixEnv}
              />
            )}
          </Show>
        </div>
      )}
    </Show>
  );
}
