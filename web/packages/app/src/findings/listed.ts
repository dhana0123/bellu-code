/** Pure severity-filter rules for the summary cards. No store imports, so it stays independent of filter storage. */
export type SeverityFilter = "all" | "critical" | "high" | "medium" | "low" | "info";

/** Activating a card selects its severity; activating the active card clears the filter. */
export function toggleSeverity<S extends string>(current: S | "all", severity: S): S | "all" {
  return current === severity ? "all" : severity;
}

/** Info findings are inventory, so the list hides them unless the severity filter is `info`. */
export function listedRows<R extends { severity: string }>(rows: readonly R[], severity: string): R[] {
  return severity === "info" ? [...rows] : rows.filter((r) => r.severity !== "info");
}
