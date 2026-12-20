import type { ScannerEntry, ScannerPage, ScanRoot } from "@bellucode/client";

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

/** The `belluScan` status of the scanner list; absent on servers that do not report it. */
export type BelluScanStatus = NonNullable<ScannerPage["belluScan"]>;

/**
 * Engines that can run for a project, always in picker order. When the server reports the bellu-scan status, engines
 * come only from bellu-scan entries, so an unavailable bellu-scan leaves none ("Not installed"). Servers that do not
 * report it keep the older fallback: the project's latest scan, else every engine.
 */
export function availableEngines(
  scanners: readonly ScannerEntry[],
  root: ScanRoot | undefined,
  status?: BelluScanStatus,
): readonly Engine[] {
  const fromScanners = scanners
    .filter((item) => item.name === "bellu-scan")
    .flatMap((item) => KIND_ENGINES[item.kind] ?? []);
  if (status) return ENGINES.filter((engine) => status.available && fromScanners.includes(engine));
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

