import { createRequester, createScansApi } from "@bellucode/client";
import {
  Alert,
  AlertDescription,
  Button,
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
import { For, Show, createEffect, on, onCleanup, onMount } from "solid-js";
import { useEvents, type EventListener } from "../events/provider";
import { ScreenError, describeError } from "../shell/errors";
import { createCveState, describeCve } from "./cve";
import { EngineList } from "./engines";
import { createScannersStore, formatDuration, totalMs, type ScannersApi } from "./store";

const busy = (root: { status: string }) => root.status === "queued" || root.status === "running";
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

  return (
    <section data-screen="Scanners" aria-label="Scanners" class="flex flex-col gap-4 p-6">
      <header class="flex items-center gap-3">
        <h1 class="text-2xl font-semibold text-foreground">Scanners</h1>
        <Show when={store.roots().length > 0}>
          <DropdownMenu>
            <DropdownMenuTrigger as={Button} variant="outline" size="sm" aria-label={`${store.project()?.path ?? ""}, project`}>
              {store.project()?.path}
              <Icon name="chevron-down" size={16} />
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <For each={store.roots()}>
                {(root) => <DropdownMenuItem onSelect={() => store.pick(root.path)}>{root.path}</DropdownMenuItem>}
              </For>
            </DropdownMenuContent>
          </DropdownMenu>
        </Show>
      </header>
      <ScreenError error={store.error()} onRetry={() => void store.load()}>
        <Show when={store.loading() && store.scanners().length === 0 && store.roots().length === 0}>
          <p role="status" class="text-sm text-muted-foreground">
            Loading scanners
          </p>
        </Show>
        <Show when={cve.state().type !== "unsupported"}>
          <Show
            when={cveData() && !cveData()!.dbInstalled}
            fallback={
              <p data-state={cve.state().type} role="status" class="text-sm text-muted-foreground">
                {(() => {
                  const current = cve.state();
                  const data = cveData();
                  if (current.type === "loading") return data ? describeCve(data) : "Loading CVE data";
                  if (current.type === "ready") return describeCve(current.data);
                  return "CVE data status is unavailable";
                })()}
              </p>
            }
          >
            {/* Passive information, not an error: a polite status keeps it out of role=alert. */}
            <Alert variant="warning" role="status">
              <AlertDescription>{describeCve(cveData()!)}</AlertDescription>
            </Alert>
          </Show>
        </Show>
        <Show when={store.project()}>
          {(root) => (
            <>
              <div class="flex flex-wrap items-center gap-4">
                <Button
                  disabled={store.starting() || busy(root()) || store.selected().length === 0}
                  onClick={() => void store.start()}
                >
                  {busy(root()) ? "Scanning" : "Start scan"}
                </Button>
                <p class="text-sm text-muted-foreground">
                  {store.selected().length} selected · ~{formatDuration(totalMs(store.selected(), root()))}
                </p>
              </div>
              <Show when={busy(root())}>
                <div class="flex items-center gap-3">
                  <Progress
                    aria-label="Scan progress"
                    value={store.progress()?.percent}
                    class="max-w-md"
                  />
                  <span role="status" class="text-sm text-muted-foreground">
                    {store.progress()?.percent === undefined ? "Running" : `${store.progress()?.percent}%`}
                  </span>
                </div>
              </Show>
              <EngineList
                root={root()}
                engines={store.available()}
                selected={store.selected()}
                progress={store.progress()}
                onToggle={store.toggle}
              />
            </>
          )}
        </Show>
        <Show when={store.scanners().length > 0}>
          <Table aria-label="Scanners">
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Kind</TableHead>
                <TableHead>Version</TableHead>
                <TableHead>License</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <For each={store.scanners()}>
                {(scanner) => (
                  <TableRow>
                    <TableCell>{scanner.name}</TableCell>
                    <TableCell>{scanner.kind}</TableCell>
                    <TableCell>{scanner.version}</TableCell>
                    <TableCell>{scanner.license}</TableCell>
                  </TableRow>
                )}
              </For>
            </TableBody>
          </Table>
        </Show>
      </ScreenError>
    </section>
  );
}
