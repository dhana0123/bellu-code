import { createRequester, createScansApi, type ProjectInfo, type State } from "@bellucode/client";
import { Button, Checkbox, Logo, toast } from "@bellucode/ui";
import { ArrowLeft, ArrowRight, Check } from "lucide-solid";
import { For, Show, createEffect, createSignal, on, onCleanup, onMount, type JSX } from "solid-js";
import { useClient } from "../events/provider";
import { FolderBrowser } from "../projects/folder-browser";
import { describeError } from "../shell/errors";
import type { SettingsApi } from "../settings/api";
import { ProvidersPanel } from "../settings/providers-panel";
import { createIntelState } from "../scanners/intel";
import { classifyTrigger } from "../scanners/outcome";
import { useSetup } from "./gate";
import { finishEnabled, progress, scanOnFinish } from "./logic";
import { defaultOwnGraphApi, type OwnGraphApi } from "./own-graph-logic";
import { OwnGraphDialog } from "./own-graph-dialog";
import { IntelStepPanel } from "./intel-step";
import { SkipWarning } from "./skip-warning";
type ScansApi = ReturnType<typeof createScansApi>;
export const FINISH_FAILED = "Could not finish setup. Try again.";
export const SKIP_FAILED = "Could not record the skip. Try again.";
export const SCAN_FAILED = "The scan could not be started. Start it from the Scanners page.";
export const PROGRESS_UNAVAILABLE = "Setup progress is unavailable.";
const LINK =
  "text-foreground underline underline-offset-4 transition-colors duration-120 hover:text-muted-foreground " +
  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm";
const CARD = "flex flex-col gap-4 rounded-2xl border border-hairline bg-layer-1 p-5 shadow-sm";
const PAGES = ["welcome", "provider", "intel", "project"] as const;
const LAST = PAGES.length - 1;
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
  const [page, setPage] = createSignal(0);
  const [moreBelow, setMoreBelow] = createSignal(false);
  const [moreAbove, setMoreAbove] = createSignal(false);
  let scroller: HTMLDivElement | undefined;
  // Shadows on the header and footer show only while content is hidden behind them.
  const measure = () => {
    if (!scroller) return;
    setMoreAbove(scroller.scrollTop > 1);
    setMoreBelow(scroller.scrollTop + scroller.clientHeight < scroller.scrollHeight - 1);
  };
  onMount(() => {
    measure();
    if (typeof ResizeObserver === "undefined" || !scroller) return;
    const ro = new ResizeObserver(measure);
    ro.observe(scroller);
    if (scroller.firstElementChild) ro.observe(scroller.firstElementChild);
    onCleanup(() => ro.disconnect());
  });
  createEffect(
    on(page, () => {
      scroller?.scrollTo?.({ top: 0 });
      queueMicrotask(measure);
    }),
  );
  const next = () => setPage((n) => Math.min(LAST, n + 1));
  const back = () => setPage((n) => Math.max(0, n - 1));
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
    if (result.ok) {
      setSkipOpen(false);
      next();
    } else setSkipError(SKIP_FAILED);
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
  const finish = async (withScan = true) => {
    if (busy()) return;
    setBusy(true);
    setFinishError(undefined);
    const root = project()?.root;
    const scan = scanOnFinish(root, withScan && scanNow());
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
    const done = () => p().checks;
    const onSkip = () => {
      const n = PAGES[page()];
      if (n === "intel" && !done().intel) setSkipOpen(true);
      else if (n === "project") void finish(false);
      else next();
    };
    const canNext = () => {
      const n = PAGES[page()];
      if (n === "provider") return done().provider;
      if (n === "intel") return done().intel;
      return true;
    };
    return (
      <>
        <header
          data-part="topbar"
          class="flex shrink-0 items-center justify-between gap-3 px-6 py-3"
        >
          <Show when={page() > 0} fallback={<span />}>
            <Logo variant="mark" class="size-6" />
          </Show>
          <Show when={page() > 0}>
            <div class="flex items-center gap-3">
              <ol class="flex items-center gap-1.5" aria-label="Setup steps">
                <For each={PAGES.slice(1)}>
                  {(_, i) => (
                    <li
                      data-dot={i() + 1}
                      data-active={page() === i() + 1}
                      class="h-1.5 w-6 rounded-full bg-hairline transition-colors duration-150 data-[active=true]:bg-primary"
                    />
                  )}
                </For>
              </ol>
              <span data-part="progress" class="text-[12px] text-muted-foreground">
                {p().label}
              </span>
            </div>
          </Show>
        </header>
        <div class="relative min-h-0 flex-1">
        <div ref={scroller} onScroll={measure} class="h-full overflow-y-auto">
          <div class={`mx-auto flex w-full max-w-[560px] flex-col gap-4 px-6 py-6 ${page() === 0 ? "min-h-full justify-center" : ""}`}>
            <Show when={page() === 0}>
              <div data-part="welcome" class="flex flex-col items-center gap-3 text-center">
                <Logo variant="mark" class="size-20" />
                <h1 class="mt-4 text-[24px] font-semibold text-foreground">Build Secure Projects</h1>
                <p class="text-[14px] text-muted-foreground">Security-first code generation AI agent</p>
              </div>
            </Show>
            <Show when={page() === 1}>
              <section class={CARD} data-part="step-provider">
                <StepHeader n={1} title="Connect a model provider" done={done().provider} label="Required" />
                <ProvidersPanel api={props.settings} compact onConnected={() => void setup.refetch()} />
              </section>
            </Show>
            <Show when={page() === 2}>
              <section class={CARD} data-part="step-intel">
                <StepHeader n={2} title="Sign in to Bellu Intel" done={done().intel} label="Optional" />
                <IntelStepPanel intel={intel} />
                <Show when={!done().intel}>
                  <p class="text-center text-[12px] leading-4 text-muted-foreground">
                    Running your own server?{" "}
                    <button type="button" class={LINK} onClick={() => void openGraph()}>
                      Use your own graph
                    </button>
                  </p>
                </Show>
                <Show when={skipOpen() && !done().intel}>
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
            </Show>
            <Show when={page() === 3}>
              <section class={CARD} data-part="step-project">
                <StepHeader n={3} title="Choose a project folder" done={done().project || project() !== null} label="Optional" />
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
              <Show when={!finishEnabled(s())}>
                <p data-part="finish-hint" class="text-[12px] text-muted-foreground">
                  Connect a model provider to finish. Bellu Intel and a project are optional.{" "}
                  <button type="button" class={LINK} onClick={() => setPage(1)}>
                    Connect a provider
                  </button>
                </p>
              </Show>
              <Show when={finishError()}>
                <p role="alert" data-part="finish-error" class="text-[12px] text-danger">
                  {finishError()}
                </p>
              </Show>
            </Show>
          </div>
        </div>
        {/* Same fades as the session timeline: content melts into the background instead of ending in a hard cut. */}
        <div
          aria-hidden="true"
          data-fade="top"
          class={`pointer-events-none absolute inset-x-0 top-0 h-6 bg-gradient-to-b from-background to-transparent transition-opacity duration-150 ${moreAbove() ? "opacity-100" : "opacity-0"}`}
        />
        <div
          aria-hidden="true"
          data-fade="bottom"
          class={`pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t from-background to-transparent transition-opacity duration-150 ${moreBelow() ? "opacity-100" : "opacity-0"}`}
        />
        </div>
        <footer data-part="footer" class="flex shrink-0 items-center gap-2 bg-background px-6 py-4">
          <div class="mx-auto flex w-full max-w-[560px] items-center gap-2">
            <Show when={page() > 0}>
              <Button variant="ghost" size="sm" onClick={back}>
                <ArrowLeft size={14} />
                Back
              </Button>
            </Show>
            <span class="flex-1" />
            <Button variant="ghost" size="sm" disabled={busy()} onClick={onSkip}>
              Skip
            </Button>
            <Show
              when={page() < LAST}
              fallback={
                <Button disabled={!finishEnabled(s()) || busy()} onClick={() => void finish()}>
                  Finish
                </Button>
              }
            >
              <Button disabled={!canNext()} onClick={next}>
                {page() === 0 ? "Get started" : "Next"}
                <ArrowRight size={14} />
              </Button>
            </Show>
          </div>
        </footer>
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
    <div data-setup-onboarding class="flex h-screen w-screen flex-col overflow-hidden bg-background text-foreground">
      <Show
        when={status()}
        fallback={
          <div role="alert" data-part="progress-unavailable" class="m-auto flex flex-col items-start gap-2 text-[13px] text-danger">
            {PROGRESS_UNAVAILABLE}
            <Button variant="outline" size="sm" onClick={() => void setup.retry()}>
              Retry
            </Button>
          </div>
        }
      >
        {(s) => body(s)}
      </Show>
    </div>
  );
}
