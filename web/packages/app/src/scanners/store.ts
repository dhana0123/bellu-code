import type { Event, ScannerEntry, ScanRoot, ScansApi } from "@bellucode/client";
import { createMemo, createSignal } from "solid-js";
import { applyProgressLine, emptyRun } from "./progress";

/** bellu-scan engines in the order the picker lists them. Code analysis is the slowest and comes last. */
export const ENGINES = ["secrets", "iac", "crypto", "vuln", "sbom", "ai", "code"] as const;
export type Engine = (typeof ENGINES)[number];

export const isEngine = (name: string): name is Engine => (ENGINES as readonly string[]).includes(name);

/** Engines that start unchecked and carry the "slow" badge. */
export const SLOW: ReadonlySet<Engine> = new Set<Engine>(["code"]);

/** Rough durations in ms. The API reports no per-engine time, so the picker labels them approximate. */
const DEFAULT_MS: Record<Engine, number> = {
  secrets: 5_000,
  iac: 3_000,
  crypto: 2_000,
  vuln: 40_000,
  sbom: 20_000,
  ai: 5_000,
  code: 120_000,
};
const CODE_COLD_MS = 24 * 60_000;

export type { ScannerEntry, ScanRoot };

/** Scan kinds the server serves with bellu-scan, and the engines that feed each of them. */
const KIND_ENGINES: Record<string, readonly Engine[]> = {
  sbom: ["sbom"],
  vulnerability: ["vuln"],
  misconfiguration: ["iac", "ai"],
  secret: ["secrets"],
  posture: ["iac"],
  data_classification: ["secrets"],
  ai_inventory: ["ai"],
  code: ["code", "crypto", "ai"],
};

/**
 * Engines that can run for a project: those of the kinds bellu-scan serves, else those of the project's latest scan,
 * else every engine. Always in picker order.
 */
export function availableEngines(scanners: readonly ScannerEntry[], root: ScanRoot | undefined): readonly Engine[] {
  const fromScanners = scanners
    .filter((item) => item.name === "bellu-scan")
    .flatMap((item) => KIND_ENGINES[item.kind] ?? []);
  const fromRoot = (root?.engines ?? []).map((item) => item.name).filter(isEngine);
  const names = new Set<string>(fromScanners.length > 0 ? fromScanners : fromRoot.length > 0 ? fromRoot : ENGINES);
  return ENGINES.filter((engine) => names.has(engine));
}

/** Checked engines: the stored choice limited to what can run, else everything except the slow engines. */
export function selectedEngines(stored: readonly string[] | undefined, available: readonly Engine[]): readonly Engine[] {
  if (stored === undefined) return available.filter((engine) => !SLOW.has(engine));
  return available.filter((engine) => stored.includes(engine));
}

/** Checks or unchecks one engine, keeping picker order. */
export function toggleEngine(selected: readonly Engine[], engine: Engine, on: boolean): readonly Engine[] {
  const next = new Set(selected);
  if (on) next.add(engine);
  else next.delete(engine);
  return ENGINES.filter((item) => next.has(item));
}

/** Code analysis stays cold until the project's latest scan ran it. */
export const isCold = (root: ScanRoot | undefined) =>
  !(root?.engines ?? []).some((item) => item.name === "code" && item.status === "ran");

export const estimateMs = (engine: Engine, root: ScanRoot | undefined) =>
  engine === "code" && isCold(root) ? CODE_COLD_MS : DEFAULT_MS[engine];

export const totalMs = (engines: readonly Engine[], root: ScanRoot | undefined) =>
  engines.reduce((sum, engine) => sum + estimateMs(engine, root), 0);

/** Whole seconds below a minute, whole minutes from there. */
export function formatDuration(ms: number): string {
  if (ms < 60_000) return `${Math.max(1, Math.round(ms / 1000))} s`;
  return `${Math.round(ms / 60_000)} min`;
}

export type EngineState = "idle" | "waiting" | "running" | "ran" | "skipped" | "failed";

/** What a running scan has reported so far for one project; the progress stream fills it in. */
export interface RunProgress {
  /** Engines whose start was reported. */
  started: readonly string[];
  /** End status by engine. */
  ended: Readonly<Record<string, EngineState>>;
  /** Whole percent of the run, once reported. */
  percent?: number;
}

/**
 * The row indicator of one engine. While no scan of the project runs, every engine is idle. During a run an engine
 * shows its end status once reported, running once started, waiting while it is planned but the run has not named
 * its engines yet, and idle when it is not part of the run.
 */
export function engineState(
  engine: Engine,
  root: ScanRoot | undefined,
  progress: RunProgress | undefined,
  planned: boolean,
): EngineState {
  if (!root || (root.status !== "queued" && root.status !== "running")) return "idle";
  const ended = progress?.ended[engine];
  if (ended) return ended;
  const started = progress?.started ?? [];
  if (started.includes(engine)) return "running";
  if (started.length > 0) return "idle";
  return planned ? "waiting" : "idle";
}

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

/** State of the Scanners screen: scanner list, projects, and the per-project engine choice. */
export function createScannersStore(api: ScannersApi, storage: ChoiceStorage | undefined = defaultStorage()) {
  const [scanners, setScanners] = createSignal<readonly ScannerEntry[]>([]);
  const [roots, setRoots] = createSignal<readonly ScanRoot[]>([]);
  const [loading, setLoading] = createSignal(true);
  const [error, setError] = createSignal<unknown>();
  const [picked, setPicked] = createSignal<string>();
  const [choice, setChoice] = createSignal<Choice>(readChoice(storage));
  const [runs, setRuns] = createSignal<Readonly<Record<string, RunProgress>>>({});
  const [starting, setStarting] = createSignal(false);
  const [startError, setStartError] = createSignal<unknown>();
  const [notice, setNotice] = createSignal<string>();
  let attempt = 0;

  /** The picked project, else the first one. */
  const project = createMemo(() => roots().find((root) => root.path === picked()) ?? roots()[0]);
  const progress = createMemo(() => {
    const root = project();
    return root ? runs()[root.path] : undefined;
  });
  const available = createMemo(() => availableEngines(scanners(), project()));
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
    if (s.status === "fulfilled") setScanners(s.value.items ?? []);
    if (r.status === "fulfilled") setRoots(r.value.items ?? []);
    const failure = s.status === "rejected" ? s.reason : r.status === "rejected" ? r.reason : undefined;
    setError(failure);
    setLoading(false);
  }

  /** Re-reads the project list without the loading state, so a running screen does not flash. */
  async function refreshRoots() {
    try {
      const page = await api.roots();
      setRoots(page.items ?? []);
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
  /** The optimistic toggle: the choice changes at once and is saved. A failed save keeps the on-screen choice. */
  function toggle(engine: Engine, on: boolean) {
    const root = project();
    if (!root || root.status === "queued" || root.status === "running") return;
    const next = toggleEngine(selected(), engine, on);
    const merged = { ...choice(), [root.path]: [...next] };
    setChoice(merged);
    try {
      storage?.setItem(STORAGE_KEY, JSON.stringify(merged));
    } catch {
      // Storage may be full or blocked; the choice still holds for this session.
    }
  }

  return {
    scanners,
    roots,
    loading,
    error,
    project,
    pick: (path: string) => setPicked(path),
    available,
    selected,
    toggle,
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
