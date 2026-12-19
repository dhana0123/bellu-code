import { createRequester, createScansApi } from "@bellucode/client";
import {
  Alert,
  AlertDescription,
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Progress,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
} from "@bellucode/ui";
import { Check, LoaderCircle, Minus, Play } from "lucide-solid";
import { For, Show, createEffect, on, onCleanup, onMount } from "solid-js";
import { useEvents, type EventListener } from "../events/provider";
import { ScreenError, describeError } from "../shell/errors";
import { createCveState, describeCve } from "./cve";
import { EngineList } from "./engines";
import { createScannersStore, formatDuration, totalMs, type ScannersApi } from "./store";

const busy = (root: { status: string }) => root.status === "queued" || root.status === "running";
/** Last folder name of a project path, for the switcher. */
const projectName = (path: string) => path.split(/[\\/]/).filter(Boolean).at(-1) ?? path;
const defaultApi = () => createScansApi(createRequester({ baseUrl: "" }));

/**
 * Scanners screen: project switcher, engine toggle cards, start button with progress, CVE data status and the
 * scanners the server offers. Results of a run arrive as toasts.
 */
export function ScannersPage(props: { api?: ScannersApi; listen?: (listener: EventListener) => () => void }) {
  const api = props.api ?? defaultApi();
  const store = createScannersStore(api);
  const cve = createCveState(api);
  const listen = props.listen ?? useEvents().listen;
  onMount(() => {
    onCleanup(listen((event) => store.applyEvent(event)));
    void store.load();
    void cve.load();
  });

  // A project that was running and no longer is: report how the run ended.
  createEffect(
    on(
      () => [store.project()?.path, store.project()?.status] as const,
      ([path, status], previous) => {
        if (!previous || previous[0] !== path || !previous[1] || !status) return;
        const wasBusy = previous[1] === "queued" || previous[1] === "running";
        if (!wasBusy || status === "queued" || status === "running") return;
        if (status === "failed") toast.error(`Scan of ${path} failed.`);
        else toast.success(`Scan of ${path} finished.`);
      },
    ),
  );
  createEffect(() => {
    const failure = store.startError();
    if (failure) toast.error(describeError(failure));
  });
  createEffect(() => {
    const notice = store.notice();
    if (notice) toast.info(notice);
  });

  const cveData = () => {
    const current = cve.state();
    return current.type === "unsupported" ? undefined : current.data;
  };

  const HEADING = "px-1 text-[13px] font-semibold text-foreground";
  /** All, some or none of the installed engines are checked. */
  const allState = () => {
    const n = store.selected().length;
    return n === 0 ? "none" : n === store.available().length ? "all" : "some";
  };
  const setAll = (on: boolean) => {
    for (const engine of store.available()) if (store.selected().includes(engine) !== on) store.toggle(engine, on);
  };
  const BOX = "flex size-4 shrink-0 items-center justify-center rounded border transition-colors duration-120";

  return (
    <section data-screen="Scanners" aria-label="Scanners" class="h-full overflow-y-auto">
      <div class="mx-auto flex w-full max-w-3xl flex-col gap-4 px-6 py-6">
        {/* Topbar: the project switcher, then the page name, as a breadcrumb. */}
        <header class="flex h-9 min-w-0 items-center gap-1.5">
          <Show
            when={store.roots().length > 0}
            fallback={<span class="text-[13px] text-muted-foreground">No project</span>}
          >
            <DropdownMenu>
              <DropdownMenuTrigger
                aria-label={`${store.project()?.path ?? ""}, project`}
                class="-ms-2 inline-flex h-8 min-w-0 max-w-96 items-center gap-1.5 rounded-md px-2 text-[13px] font-medium text-foreground transition-colors duration-120 hover:bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <Icon name="folder" size={14} class="shrink-0 text-icon-muted" />
                <span class="min-w-0 truncate" title={store.project()?.path}>
                  {projectName(store.project()?.path ?? "")}
                </span>
                <Icon name="chevron-down" size={13} class="shrink-0 text-icon-muted" />
              </DropdownMenuTrigger>
              <DropdownMenuContent class="max-h-80 w-80 overflow-y-auto">
                <For each={store.roots()}>
                  {(root) => (
                    <DropdownMenuItem class="flex items-center gap-2 text-[13px]" onSelect={() => store.pick(root.path)}>
                      <Icon name="folder" size={13} class="shrink-0 text-icon-muted" />
                      <span class="flex min-w-0 flex-1 flex-col">
                        <span class="truncate text-foreground">{projectName(root.path)}</span>
                        <span class="truncate font-mono text-[11px] text-muted-foreground">{root.path}</span>
                      </span>
                      <Show when={busy(root)}>
                        <span aria-hidden="true" class="size-1.5 shrink-0 animate-pulse rounded-full bg-info" />
                      </Show>
                      <Show when={root.path === store.project()?.path}>
                        <Check size={13} class="shrink-0 text-foreground" />
                      </Show>
                    </DropdownMenuItem>
                  )}
                </For>
              </DropdownMenuContent>
            </DropdownMenu>
          </Show>
          <span aria-hidden="true" class="text-[13px] text-fg-faint">
            /
          </span>
          <h1 class="shrink-0 text-[13px] text-muted-foreground">Scanners</h1>
        </header>
        <ScreenError error={store.error()} onRetry={() => void store.load()}>
          <Show when={store.loading() && store.scanners().length === 0 && store.roots().length === 0}>
            <p role="status" class="text-[13px] text-muted-foreground">
              Loading scanners
            </p>
          </Show>
          <Show when={cve.state().type !== "unsupported" && cveData() && !cveData()!.dbInstalled}>
            {/* Passive information, not an error: a polite status keeps it out of role=alert. */}
            <Alert variant="warning" role="status">
              <AlertDescription>{describeCve(cveData()!)}</AlertDescription>
            </Alert>
          </Show>
          <Show when={store.project()}>
            {(root) => (
              <>
                {/* Toolbar: select all, the summary and CVE state on the left, the one Scan button on the right. */}
                <div class="flex flex-wrap items-center gap-3 border-b border-hairline pb-3">
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={allState() === "all" ? "true" : allState() === "some" ? "mixed" : "false"}
                    aria-label="Select all scanners"
                    disabled={busy(root()) || store.available().length === 0}
                    onClick={() => setAll(allState() !== "all")}
                    class="inline-flex h-7 items-center gap-2 rounded-md px-1.5 text-[12px] text-muted-foreground transition-colors duration-120 hover:bg-hover hover:text-foreground disabled:pointer-events-none disabled:opacity-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <span
                      aria-hidden="true"
                      class={cn(BOX, allState() === "none" ? "border-hairline-strong" : "border-primary bg-primary text-primary-foreground")}
                    >
                      <Show when={allState() === "all"}>
                        <Check size={11} />
                      </Show>
                      <Show when={allState() === "some"}>
                        <Minus size={11} />
                      </Show>
                    </span>
                    All
                  </button>
                  <span class="text-[12px] tabular-nums text-muted-foreground">
                    {store.selected().length} of {store.available().length} selected · ~{formatDuration(totalMs(store.selected(), root()))}
                  </span>
                  <Show when={cve.state().type !== "unsupported" && !(cveData() && !cveData()!.dbInstalled)}>
                    <span data-state={cve.state().type} role="status" class="hidden items-center gap-1.5 text-[12px] text-muted-foreground sm:flex">
                      <span
                        aria-hidden="true"
                        class={cn(
                          "size-1.5 shrink-0 rounded-full",
                          cve.state().type === "ready" ? "bg-success" : cve.state().type === "loading" ? "bg-warning" : "bg-fg-faint",
                        )}
                      />
                      {(() => {
                        const current = cve.state();
                        const data = cveData();
                        if (current.type === "loading") return data ? describeCve(data) : "Loading CVE data";
                        if (current.type === "ready") return describeCve(current.data);
                        return "CVE data status is unavailable";
                      })()}
                    </span>
                  </Show>
                  <span class="flex-1" />
                  <Button
                    size="sm"
                    disabled={store.starting() || busy(root()) || store.selected().length === 0}
                    onClick={() => void store.start()}
                  >
                    <Show when={busy(root())} fallback={<Play size={13} />}>
                      <LoaderCircle size={13} class="animate-spin" />
                    </Show>
                    {busy(root()) ? "Scanning" : "Start scan"}
                  </Button>
                </div>
                <Show when={busy(root())}>
                  <div class="flex items-center gap-3">
                    <Progress aria-label="Scan progress" value={store.progress()?.percent} class="h-1.5 flex-1" />
                    <span role="status" class="w-14 shrink-0 text-end text-[12px] tabular-nums text-muted-foreground">
                      {store.progress()?.percent === undefined ? "Running" : `${store.progress()?.percent}%`}
                    </span>
                  </div>
                </Show>
                <section aria-label="Engines" class="flex flex-col gap-1.5">
                  <div class="flex h-8 items-center gap-2">
                    <h2 class={HEADING}>Scanner types</h2>
                    <span class="text-[12px] tabular-nums text-muted-foreground">{store.available().length} installed</span>
                  </div>
                  <EngineList
                    root={root()}
                    engines={store.available()}
                    selected={store.selected()}
                    progress={store.progress()}
                    onToggle={store.toggle}
                  />
                </section>
              </>
            )}
          </Show>
          <Show when={store.scanners().length > 0}>
            <section aria-label="Installed scanners" class="flex flex-col gap-1.5">
              <div class="flex h-8 items-center gap-2">
                <h2 class={HEADING}>Installed scanners</h2>
                <span class="text-[12px] tabular-nums text-muted-foreground">{store.scanners().length}</span>
              </div>
              <Table aria-label="Scanners" class="overflow-hidden rounded-lg border border-hairline bg-layer-1 text-[13px]">
                <TableHeader>
                  <TableRow class="border-hairline hover:bg-transparent">
                    <TableHead class="h-9 text-[12px] font-medium text-muted-foreground">Name</TableHead>
                    <TableHead class="h-9 text-[12px] font-medium text-muted-foreground">Kind</TableHead>
                    <TableHead class="h-9 text-[12px] font-medium text-muted-foreground">Version</TableHead>
                    <TableHead class="h-9 text-[12px] font-medium text-muted-foreground">License</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <For each={store.scanners()}>
                    {(scanner) => (
                      <TableRow class="border-hairline hover:bg-hover/50">
                        <TableCell class="font-medium text-foreground">{scanner.name}</TableCell>
                        <TableCell class="text-muted-foreground">{scanner.kind}</TableCell>
                        <TableCell class="font-mono text-[12px] text-muted-foreground">{scanner.version}</TableCell>
                        <TableCell class="text-muted-foreground">{scanner.license}</TableCell>
                      </TableRow>
                    )}
                  </For>
                </TableBody>
              </Table>
            </section>
          </Show>
        </ScreenError>
      </div>
    </section>
  );
}
