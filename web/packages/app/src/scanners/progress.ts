import type { RunProgress } from "./engine-logic";
/** A scan.progress line decoded to what the screen shows. */
export type ProgressUpdate =
  | { type: "percent"; percent: number }
  | { type: "engine_start"; engine: string }
  | { type: "engine_end"; engine: string; status: "ran" | "skipped" | "failed" }
  | { type: "other" };
const END_STATUS = new Set(["ran", "skipped", "failed"]);
/**
 * Decodes one bellu-scan progress line (JSON, schema_version 1). A line that is not valid, has another schema version
 * or lacks a required field is `other`, so a bad line never changes the display.
 */
export function parseProgressLine(line: string): ProgressUpdate {
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    return { type: "other" };
  }
  if (typeof value !== "object" || value === null) return { type: "other" };
  const item = value as Record<string, unknown>;
  if (item.schema_version !== 1) return { type: "other" };
  if (item.type === "progress") {
    const percent = item.percent;
    return typeof percent === "number" && Number.isInteger(percent) && percent >= 0 && percent <= 100
      ? { type: "percent", percent }
      : { type: "other" };
  }
  if (item.type === "event" && typeof item.event === "object" && item.event !== null) {
    const event = item.event as Record<string, unknown>;
    if (typeof event.engine !== "string" || event.engine === "") return { type: "other" };
    if (event.kind === "engine_start") return { type: "engine_start", engine: event.engine };
    if (event.kind === "engine_end" && typeof event.status === "string" && END_STATUS.has(event.status))
      return { type: "engine_end", engine: event.engine, status: event.status as "ran" | "skipped" | "failed" };
  }
  return { type: "other" };
}
export const emptyRun = (): RunProgress => ({ started: [], ended: {} });
/** Folds one line into the run state. The percent never moves backwards within a run. */
export function applyProgressLine(run: RunProgress | undefined, line: string): RunProgress | undefined {
  const update = parseProgressLine(line);
  const base = run ?? emptyRun();
  switch (update.type) {
    case "percent":
      return { ...base, percent: Math.max(base.percent ?? 0, update.percent) };
    case "engine_start":
      return base.started.includes(update.engine) ? base : { ...base, started: [...base.started, update.engine] };
    case "engine_end":
      return {
        ...base,
        started: base.started.includes(update.engine) ? base.started : [...base.started, update.engine],
        ended: { ...base.ended, [update.engine]: update.status },
      };
    default:
      return run;
  }
}
