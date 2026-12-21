import type { Event, ScansApi } from "@bellucode/client";
import { createMemo, createSignal, getOwner, onCleanup } from "solid-js";
import type { ProjectEntry } from "../shell/logic/projects";
import { createCveState } from "./cve";
import { classifyTrigger } from "./outcome";
import { applyProgressLine, emptyRun } from "./progress";
import { joinRows, rowSummary } from "./rows";
import { applyRunMessage, needsListPoll, type RunState } from "./run-state";
import { startProgressStream } from "./stream";
import { POLL_MS } from "./stream-machine";
import {
  toggleEngine,
  availableEngines,
  selectedEngines,
  type BelluScanStatus,
  type Engine,
  type RunProgress,
  type ScannerEntry,
  type ScanRoot,
} from "./engine-logic";
export * from "./engine-logic";
/** The Bellu_Client calls this screen makes. */
export type ScannersApi = ScansApi;

export const STORAGE_KEY = "security-scanners.engines";

type Choice = Record<string, string[]>;

export interface ChoiceStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

function readChoice(storage: ChoiceStorage | undefined): Choice {
  try {
    const raw = storage?.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null) return {};
    const out: Choice = {};
    for (const [path, value] of Object.entries(parsed as Record<string, unknown>)) {
      if (Array.isArray(value) && value.every((v) => typeof v === "string")) out[path] = value as string[];
    }
    return out;
  } catch {
    return {};
  }
}

function defaultStorage(): ChoiceStorage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export interface ScannersStoreOptions {
  /** The shell's project list (`useShellData().projects`). Defaults to no projects. */
  projects?: () => readonly ProjectEntry[];
}

const isBusy = (status: string | undefined) => status === "queued" || status === "running";

const MESSAGES = {
  skipped: "Nothing changed since the last scan.",
  unavailable: "bellu-scan is unavailable.",
  queue_full: "The scan queue is full. Try again shortly.",
  failed: "Could not start the scan.",
} as const;

/**
 * State of the Scanners screen: scanner list, projects joined with scan roots, per-row trigger state, live progress
 * streams, list polling, the CVE status and the per-project engine choice.
 */
export function createScannersStore(
  api: ScannersApi,
  storage: ChoiceStorage | undefined = defaultStorage(),
  options: ScannersStoreOptions = {},
) {
  const [scanners, setScanners] = createSignal<readonly ScannerEntry[]>([]);
  const [belluScan, setBelluScan] = createSignal<BelluScanStatus>();
  const [roots, setRootsSignal] = createSignal<readonly ScanRoot[]>([]);
  const [loading, setLoading] = createSignal(true);
  const [error, setError] = createSignal<unknown>();
  const [picked, setPicked] = createSignal<string>();
  const [choice, setChoice] = createSignal<Choice>(readChoice(storage));
  const [runs, setRuns] = createSignal<Readonly<Record<string, RunProgress>>>({});
  const [starting, setStarting] = createSignal(false);
  const [startError, setStartError] = createSignal<unknown>();
  const [notice, setNotice] = createSignal<string>();
  const [rowMessages, setRowMessages] = createSignal<Readonly<Record<string, string>>>({});
  const [streamRuns, setStreamRuns] = createSignal<Readonly<Record<string, RunState>>>({});
  const [startingRows, setStartingRows] = createSignal<Readonly<Record<string, true>>>({});
  const [unavailable, setUnavailable] = createSignal(false);
  const [loadingLogs, setLoadingLogs] = createSignal<Readonly<Record<string, true>>>({});
  const logLoads = new Map<string, AbortController>();
  const cve = createCveState(api);
  let attempt = 0;
  let refreshSeq = 0;
  let disposed = false;
  let pollTimer: ReturnType<typeof setInterval> | undefined;
  const streams = new Map<string, { scanId: string; stop: () => void }>();
  const toggleSeq = new Map<string, number>();

  /** One stream per busy root with a scan id; a stream ends when its root stops being busy or the scan id changes. */
  function syncStreams(items: readonly ScanRoot[]) {
    const wanted = new Map<string, string>();
    if (!disposed) for (const item of items) if (isBusy(item.status) && item.scanId) wanted.set(item.path, item.scanId);
    for (const [path, open] of [...streams]) {
      if (wanted.get(path) === open.scanId) continue;
      open.stop();
      streams.delete(path);
    }
    for (const [path, scanId] of wanted) {
      if (streams.has(path)) continue;
      setStreamRuns((all) => Object.fromEntries(Object.entries(all).filter(([key]) => key !== path)));
      const stop = startProgressStream({
        api,
        scanId,
        onMessage: (message) =>
          setStreamRuns((all) => ({ ...all, [path]: applyRunMessage(all[path], message) })),
        reloadRoots: refreshRoots,
        isBusy: () => isBusy(roots().find((item) => item.path === path)?.status),
      });
      streams.set(path, { scanId, stop });
    }
  }

  /** Polls the list every 5 s while a busy root has no scan id to stream from. */
  function syncPoll(items: readonly ScanRoot[]) {
    const need = !disposed && needsListPoll(items);
    if (need && pollTimer === undefined) {
      pollTimer = setInterval(() => void refreshRoots(), POLL_MS);
    } else if (!need && pollTimer !== undefined) {
      clearInterval(pollTimer);
      pollTimer = undefined;
    }
  }

  /** Replaces the roots, then clears the message of a row whose status changed and updates streams and polling. */
  function setRoots(next: readonly ScanRoot[] | ((prev: readonly ScanRoot[]) => readonly ScanRoot[])) {
    const prev = roots();
    const items = typeof next === "function" ? next(prev) : next;
    setRootsSignal(items);
    const before = new Map(prev.map((item) => [item.path, item.status]));
    const changed = items.filter((item) => before.has(item.path) && before.get(item.path) !== item.status);
    if (changed.length > 0 && changed.some((item) => rowMessages()[item.path] !== undefined)) {
      const gone = new Set(changed.map((item) => item.path));
      setRowMessages((all) => Object.fromEntries(Object.entries(all).filter(([key]) => !gone.has(key))));
    }
    syncStreams(items);
    syncPoll(items);
  }

  /** Stops every stream and timer. Runs on owner cleanup. */
  function dispose() {
    disposed = true;
    for (const load of logLoads.values()) load.abort();
    logLoads.clear();
    syncStreams([]);
    syncPoll([]);
  }
  if (getOwner()) onCleanup(dispose);

  /** The picked project, else the first one. */
  const project = createMemo(() => roots().find((root) => root.path === picked()) ?? roots()[0]);
  const progress = createMemo(() => {
    const root = project();
    return root ? runs()[root.path] : undefined;
  });
  const available = createMemo(() => availableEngines(scanners(), project(), belluScan()));
  const selected = createMemo(() => {
    const root = project();
    return selectedEngines(root ? choice()[root.path] : undefined, available());
  });

  async function load() {
    const mine = ++attempt;
    setLoading(true);
    // Both requests run; the first failure is shown while whatever loaded stays on screen.
    const [s, r] = await Promise.allSettled([api.scanners(), api.roots()]);
    if (mine !== attempt) return;
    if (s.status === "fulfilled") {
      setScanners(s.value.items ?? []);
      setBelluScan(s.value.belluScan);
    }
    if (r.status === "fulfilled") setRoots(r.value.items ?? []);
    const failure = s.status === "rejected" ? s.reason : r.status === "rejected" ? r.reason : undefined;
    setError(failure);
    setLoading(false);
  }

  /**
   * Reads the stored log of a root's last scan when nothing of it is in memory, such as after a page reload or for a
   * scan that ended before this page opened. A running scan has a live stream instead. The server keeps a bounded
   * history, so a scan it no longer knows leaves the log empty.
   */
  async function loadLog(path: string) {
    const root = roots().find((item) => item.path === path);
    if (disposed || !root?.scanId || !api.openStream || isBusy(root.status)) return;
    if ((streamRuns()[path]?.events.length ?? 0) > 0 || logLoads.has(path)) return;
    const control = new AbortController();
    logLoads.set(path, control);
    setLoadingLogs((all) => ({ ...all, [path]: true }));
    try {
      for await (const message of api.openStream(root.scanId, { signal: control.signal })) {
        if (disposed || control.signal.aborted) return;
        setStreamRuns((all) => ({ ...all, [path]: applyRunMessage(all[path], message) }));
        if (message.kind === "done") break;
      }
    } catch {
      // No stored log for this scan; the dock keeps its empty state.
    } finally {
      logLoads.delete(path);
      setLoadingLogs((all) => Object.fromEntries(Object.entries(all).filter(([key]) => key !== path)) as Record<string, true>);
    }
  }

  /** Re-reads the project list without the loading state, so a running screen does not flash. */
  async function refreshRoots() {
    const mine = ++refreshSeq;
    try {
      const page = await api.roots();
      if (mine === refreshSeq && !disposed) setRoots(page.items ?? []);
    } catch {
      // The next event or manual retry refreshes again; what is on screen stays.
    }
  }
  const setRun = (path: string, run: RunProgress | undefined) =>
    setRuns((all) => {
      const rest = Object.fromEntries(Object.entries(all).filter(([key]) => key !== path));
      return run ? { ...rest, [path]: run } : rest;
    });
  /**
   * Starts a scan of the picked project with the checked engines. The server answers with a scan id (the project shows
   * running at once), `skipped` (nothing changed) or an error such as an unavailable scanner, which is kept for display.
   */
  async function start(force = false) {
    const root = project();
    if (!root || starting() || root.status === "queued" || root.status === "running") return;
    if (!api.startProject || selected().length === 0) return;
    setStarting(true);
    setStartError(undefined);
    setNotice(undefined);
    try {
      const result = await api.startProject({ directory: root.path, force, engines: [...selected()] });
      if (result.skipped) {
        setNotice("Nothing changed since the last scan.");
      } else {
        setRun(root.path, emptyRun());
        setRoots((items) =>
          items.map((item) => (item.path === root.path ? { ...item, status: "running", scanId: result.scanId } : item)),
        );
        void refreshRoots();
      }
    } catch (failure) {
      setStartError(failure);
    } finally {
      setStarting(false);
    }
  }
  /** Feeds a live event in: scan.progress updates the run, job.updated and server.resync re-read the projects. */
  function applyEvent(event: Event) {
    if (event.type === "scan.progress") {
      const { root, line } = event.data;
      const next = applyProgressLine(runs()[root], line);
      if (next !== runs()[root]) setRuns((all) => ({ ...all, [root]: next as RunProgress }));
    } else if (event.type === "job.updated" || event.type === "server.resync") {
      void refreshRoots().then(() => {
        // A project that is no longer running has no live run to show.
        const live = new Set(roots().filter((r) => r.status === "queued" || r.status === "running").map((r) => r.path));
        setRuns((all) => Object.fromEntries(Object.entries(all).filter(([path]) => live.has(path))));
      });
    }
  }
  const setRowMessage = (path: string, message: string | undefined) =>
    setRowMessages((all) => {
      const rest = Object.fromEntries(Object.entries(all).filter(([key]) => key !== path));
      return message ? { ...rest, [path]: message } : rest;
    });
  /**
   * Sets the auto-scan flag of one project. The new value shows at once; the server's stored root then replaces the
   * row, and a failure restores the value held before and leaves a message on that row. Only the latest toggle of a
   * path settles the row, so overlapping toggles cannot overwrite each other.
   */
  async function setAutoScan(path: string, value: boolean) {
    const set = api.setAutoScan;
    const current = roots().find((item) => item.path === path);
    if (!set || !current) return;
    const previous = current.autoScan;
    const mine = (toggleSeq.get(path) ?? 0) + 1;
    toggleSeq.set(path, mine);
    setRowMessage(path, undefined);
    const patch = (autoScan: boolean | undefined) =>
      setRoots((items) => items.map((item) => (item.path === path ? { ...item, autoScan } : item)));
    patch(value);
    try {
      const stored = await set.call(api, path, value);
      if (toggleSeq.get(path) !== mine) return;
      setRoots((items) => items.map((item) => (item.path === path ? stored : item)));
    } catch (failure) {
      if (toggleSeq.get(path) !== mine) return;
      patch(previous);
      setRowMessage(path, failure instanceof Error && failure.message ? failure.message : "Could not change auto-scan.");
    }
  }
  /** Engines that can run for one project path. */
  const availableFor = (path: string) => availableEngines(scanners(), roots().find((item) => item.path === path), belluScan());
  /** Checked engines of one project path. */
  const selectedFor = (path: string) => selectedEngines(choice()[path], availableFor(path));
  /** The optimistic toggle for one project path: the choice changes at once and is saved. A busy project is left alone. */
  function toggleFor(path: string, engine: Engine, on: boolean) {
    const root = roots().find((item) => item.path === path);
    if (root && isBusy(root.status)) return;
    const next = toggleEngine(selectedFor(path), engine, on);
    const merged = { ...choice(), [path]: [...next] };
    setChoice(merged);
    try {
      storage?.setItem(STORAGE_KEY, JSON.stringify(merged));
    } catch {
      // Storage may be full or blocked; the choice still holds for this session.
    }
  }
  /** The optimistic toggle of the picked project. */
  function toggle(engine: Engine, on: boolean) {
    const root = project();
    if (root) toggleFor(root.path, engine, on);
  }
  /**
   * Starts a scan of one row's project with its checked engines. At most one request per row is in flight; the
   * outcome becomes the row message and a started scan shows the row queued at once.
   */
  async function startRow(path: string, force = false) {
    if (disposed || startingRows()[path] || !api.startProject) return;
    const root = roots().find((item) => item.path === path);
    const engines = selectedEngines(choice()[path], availableEngines(scanners(), root, belluScan()));
    if (engines.length === 0) return;
    setStartingRows((all) => ({ ...all, [path]: true }));
    setRowMessage(path, undefined);
    try {
      let outcome;
      try {
        outcome = classifyTrigger(await api.startProject({ directory: path, force, engines: [...engines] }));
      } catch (failure) {
        outcome = classifyTrigger(failure);
      }
      switch (outcome.type) {
        case "started": {
          const scanId = outcome.scanId;
          setRoots((items) =>
            items.some((item) => item.path === path)
              ? items.map((item) => (item.path === path ? { ...item, status: "queued", scanId } : item))
              : [...items, { path, status: "queued", engines: [], scanId } as ScanRoot],
          );
          void refreshRoots();
          break;
        }
        case "invalid":
          setRowMessage(path, outcome.message || MESSAGES.failed);
          break;
        case "unavailable":
          setUnavailable(true);
          setRowMessage(path, MESSAGES.unavailable);
          break;
        default:
          setRowMessage(path, MESSAGES[outcome.type]);
      }
    } finally {
      setStartingRows((all) => Object.fromEntries(Object.entries(all).filter(([key]) => key !== path)) as Record<string, true>);
    }
  }

  const rows = createMemo(() => joinRows(options.projects?.() ?? [], roots()));

  return {
    rows,
    rowSummary,
    isStarting: (path: string) => startingRows()[path] === true,
    loadLog,
    isLoadingLog: (path: string) => loadingLogs()[path] === true,
    startRow,
    /** True once the server reported bellu-scan unavailable; every Scan button is disabled. */
    unavailable,
    streamRuns,
    cve: cve.state,
    loadCve: cve.load,
    dispose,
    scanners,
    /** The bellu-scan status of the last scanner list; undefined when the server does not report it. */
    belluScan,
    roots,
    loading,
    error,
    project,
    pick: (path: string) => setPicked(path),
    available,
    selected,
    availableFor,
    selectedFor,
    toggleFor,
    toggle,
    setAutoScan,
    rowMessages,
    progress,
    starting,
    startError,
    notice,
    start,
    applyEvent,
    load,
  };
}

export type ScannersStore = ReturnType<typeof createScannersStore>;
