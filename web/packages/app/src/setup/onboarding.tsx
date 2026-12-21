import { createRequester, createScansApi, type ProjectInfo, type State } from "@bellucode/client";
import { Button, Checkbox, Logo, toast } from "@bellucode/ui";
import { Check } from "lucide-solid";
import { Show, createSignal, onCleanup, onMount, type JSX } from "solid-js";
import { useClient } from "../events/provider";
import { FolderBrowser } from "../projects/folder-browser";
import { describeError } from "../shell/errors";
import type { SettingsApi } from "../settings/api";
import { ProvidersPanel } from "../settings/providers-panel";
import { createIntelState } from "../scanners/intel";
import { IntelBanner } from "../scanners/intel-banner";
import { classifyTrigger } from "../scanners/outcome";
import { useSetup } from "./gate";
import { finishEnabled, progress, scanOnFinish } from "./logic";
import { defaultOwnGraphApi, type OwnGraphApi } from "./own-graph-logic";
import { OwnGraphDialog } from "./own-graph-dialog";
import { SkipWarning } from "./skip-warning";
type ScansApi = ReturnType<typeof createScansApi>;
export const FINISH_FAILED = "Could not finish setup. Try again.";
export const SKIP_FAILED = "Could not record the skip. Try again.";
export const SCAN_FAILED = "The scan could not be started. Start it from the Scanners page.";
export const PROGRESS_UNAVAILABLE = "Setup progress is unavailable.";
const LINK =
  "text-foreground underline underline-offset-4 transition-colors duration-120 hover:text-muted-foreground " +
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm";
const CARD = "flex flex-col gap-3 rounded-lg border border-hairline bg-layer-1 p-4";
function StepHeader(props: { n: number; title: string; done: boolean; label?: string }) {
  return (
    <div class="flex items-center gap-2" data-step={props.n} data-done={props.done}>
      <span
        aria-hidden="true"
        class={`inline-flex size-5 shrink-0 items-center justify-center rounded-full text-[11px] ${
          props.done ? "bg-primary text-primary-foreground" : "border border-hairline text-muted-foreground"
        }`}
      >
        {props.done ? <Check size={12} /> : props.n}
      </span>
      <h2 class="flex-1 text-[14px] font-medium text-foreground">{props.title}</h2>
      <Show when={props.done}>
        <span class="sr-only">Done</span>
      </Show>
      <Show when={props.label}>
        <span data-part="step-label" class="text-[12px] text-muted-foreground">
          {props.label}
        </span>
      </Show>
    </div>
  );
}
export interface OnboardingPageProps {
  scans?: ScansApi;
  ownGraph?: OwnGraphApi;
  settings?: SettingsApi;
}
/** First-run page: connect a provider, optionally sign in to Bellu Intel, optionally add a project, then Finish. */
export function OnboardingPage(props: OnboardingPageProps) {
  const setup = useSetup();
  const client = useClient();
  const scans = props.scans ?? createScansApi(createRequester({ baseUrl: "" }));
  const intel = createIntelState(scans);
  onMount(() => {
    setup.poll(true);
    void intel.load();
  });
  onCleanup(() => {
    setup.poll(false);
    intel.dispose();
  });
  const status = () => {
    const s = setup.state();
    return s.type === "ready" ? s.status : null;
  };
  const [skipOpen, setSkipOpen] = createSignal(false);
  const [skipError, setSkipError] = createSignal<string>();
  const [graphOpen, setGraphOpen] = createSignal(false);
  const [graphConfigured, setGraphConfigured] = createSignal<State>();
  const [busy, setBusy] = createSignal(false);
  const [finishError, setFinishError] = createSignal<string>();
  const [folder, setFolder] = createSignal<string | null>(null);
  const [folderError, setFolderError] = createSignal<string>();
  const [adding, setAdding] = createSignal(false);
  const [project, setProject] = createSignal<ProjectInfo | null>(null);
  const [scanNow, setScanNow] = createSignal(false);
  const ownGraph = props.ownGraph ?? defaultOwnGraphApi();
  const openGraph = async () => {
    setGraphConfigured(await ownGraph.get().catch(() => undefined));
    setGraphOpen(true);
  };
  const skipIntel = async () => {
    setBusy(true);
    setSkipError(undefined);
    const result = await setup.skipIntel();
    setBusy(false);
    if (result.ok) setSkipOpen(false);
    else setSkipError(SKIP_FAILED);
  };
  const useFolder = async () => {
    const path = folder();
    if (!path || adding()) return;
    setAdding(true);
    setFolderError(undefined);
    try {
      const created = await client.project.create({ path });
      setProject(created);
      void setup.refetch();
    } catch (e) {
      setFolderError(describeError(e));
    } finally {
      setAdding(false);
    }
  };
  const startScan = async (directory: string) => {
    let result: unknown;
    try {
      if (!scans.startProject) throw new Error("scans API is not available");
      result = await scans.startProject({ directory, force: false });
    } catch (e) {
      result = e;
    }
    const outcome = classifyTrigger(result);
    if (outcome.type === "failed" || outcome.type === "invalid" || outcome.type === "unavailable" || outcome.type === "queue_full") {
      toast.error(SCAN_FAILED);
    }
  };
  const finish = async () => {
    if (busy()) return;
    setBusy(true);
    setFinishError(undefined);
    const root = project()?.root;
    const scan = scanOnFinish(root, scanNow());
    // Home is "/". The gate swaps to the app as soon as the finished status is read, and the router opens at the current URL.
    window.history.replaceState(null, "", "/");
    const result = await setup.finish();
    setBusy(false);
    if (!result.ok) {
      setFinishError(FINISH_FAILED);
      return;
    }
    if (scan && root) void startScan(root);
  };
  const body = (s: () => NonNullable<ReturnType<typeof status>>): JSX.Element => {
    const p = () => progress(s().steps);
    return (
      <>
        <div class="flex items-center justify-between">
          <span data-part="progress" class="text-[12px] text-muted-foreground">
            {p().label}
          </span>
        </div>
        <section class={CARD} data-part="step-provider">
          <StepHeader n={1} title="Connect a model provider" done={p().checks.provider} label="Required" />
          <ProvidersPanel api={props.settings} compact onConnected={() => void setup.refetch()} />
        </section>
        <section class={CARD} data-part="step-intel">
          <StepHeader n={2} title="Sign in to Bellu Intel" done={p().checks.intel} label="Optional" />
          <p class="text-[13px] text-muted-foreground">Exploited CVEs, risk ranking and fix guidance for your dependencies.</p>
          <IntelBanner intel={intel} />
          <Show when={!p().checks.intel}>
            <div class="flex flex-wrap items-center gap-3">
              <button type="button" class={LINK} onClick={() => void openGraph()}>
                Use your own graph
              </button>
              <Button
                variant="ghost"
                size="sm"
                class="hover:bg-hover transition-colors duration-120"
                onClick={() => setSkipOpen(true)}
              >
                Skip
              </Button>
            </div>
          </Show>
          <Show when={skipOpen() && !p().checks.intel}>
            <SkipWarning
              busy={busy()}
              error={skipError()}
              onSignIn={() => {
                setSkipOpen(false);
                void intel.signIn();
              }}
              onSkip={() => void skipIntel()}
            />
          </Show>
        </section>
        <section class={CARD} data-part="step-project">
          <StepHeader n={3} title="Choose a project folder" done={p().checks.project || project() !== null} label="Optional" />
          <FolderBrowser onChange={setFolder} />
          <Show when={folderError()}>
            <p role="alert" data-part="folder-error" class="text-[12px] text-danger">
              {folderError()}
            </p>
          </Show>
          <div class="flex flex-wrap items-center gap-3">
            <Button variant="outline" size="sm" disabled={!folder() || adding()} onClick={() => void useFolder()}>
              {project() ? "Use a different folder" : "Use this folder"}
            </Button>
            <Show when={project()}>
              <span class="truncate text-[12px] text-muted-foreground" data-part="chosen">
                {project()!.root}
              </span>
            </Show>
          </div>
          <label class="flex items-center gap-2 text-[13px] text-foreground">
            <Checkbox checked={scanNow()} disabled={!project()} onChange={(e) => setScanNow(e.currentTarget.checked)} />
            Scan it now
          </label>
        </section>
        <div class="flex flex-col items-start gap-2">
          <Button disabled={!finishEnabled(s()) || busy()} onClick={() => void finish()}>
            Finish
          </Button>
          <Show when={!finishEnabled(s())}>
            <p data-part="finish-hint" class="text-[12px] text-muted-foreground">
              Connect a model provider to finish. Bellu Intel and a project are optional.
            </p>
          </Show>
          <Show when={finishError()}>
            <p role="alert" data-part="finish-error" class="text-[12px] text-danger">
              {finishError()}
            </p>
          </Show>
        </div>
        <Show when={graphOpen()}>
        <OwnGraphDialog
          open
          onOpenChange={setGraphOpen}
          api={ownGraph}
          configured={graphConfigured()}
          onSaved={() => void setup.refetch()}
        />
        </Show>
      </>
    );
  };
  return (
    <div data-setup-onboarding class="flex min-h-screen w-screen justify-center overflow-y-auto bg-background text-foreground">
      <main class="flex w-full max-w-[560px] flex-col gap-4 px-6 py-10">
        <header class="flex flex-col items-center gap-2 text-center">
          <Logo variant="mark" class="size-12" />
          <h1 class="text-[20px] font-semibold text-foreground">Build Secure Projects</h1>
          <p class="text-[13px] text-muted-foreground">Security-first code generation AI agent</p>
        </header>
        <Show
          when={status()}
          fallback={
            <div role="alert" data-part="progress-unavailable" class="flex flex-col items-start gap-2 text-[13px] text-danger">
              {PROGRESS_UNAVAILABLE}
              <Button variant="outline" size="sm" onClick={() => void setup.retry()}>
                Retry
              </Button>
            </div>
          }
        >
          {(s) => body(s)}
        </Show>
      </main>
    </div>
  );
}
