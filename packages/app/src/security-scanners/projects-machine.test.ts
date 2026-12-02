import { describe, expect, test } from "bun:test"
import {
  canRemove,
  canScan,
  choiceValid,
  defaultChoice,
  isPartial,
  scanBody,
  idle,
  initial,
  isBusy,
  selectPolling,
  severityCounts,
  transition,
  transitionAction,
  type Root,
} from "./projects-machine"

// Validates: Requirements 34.1, 34.3, 34.6, 34.8
const root = (patch: Partial<Root> = {}): Root => ({
  path: "/p",
  source: "api",
  addedAt: "2025-01-01T00:00:00Z",
  status: "never",
  engines: [],
  severity: {},
  warnings: [],
  ...patch,
})

describe("project roots", () => {
  test("Scan now is disabled while a scan waits or runs, and when bellu-scan is unavailable", () => {
    expect(canScan(root({ status: "succeeded" }), true)).toBe(true)
    expect(canScan(root({ status: "never" }), true)).toBe(true)
    expect(canScan(root({ status: "queued" }), true)).toBe(false)
    expect(canScan(root({ status: "running" }), true)).toBe(false)
    expect(canScan(root({ status: "failed" }), false)).toBe(false)
    expect(isBusy(root({ status: "running" }))).toBe(true)
  })

  test("environment roots cannot be removed", () => {
    expect(canRemove(root({ source: "env" }))).toBe(false)
    expect(canRemove(root({ source: "user" }))).toBe(true)
    expect(canRemove(root({ source: "api" }))).toBe(true)
  })

  test("severity counts skip zeros and list known severities first", () => {
    const counts = severityCounts(root({ severity: { low: 1, zeta: 2, critical: 3, high: 0, alpha: 1 } }))
    expect(counts.map((item) => item.severity)).toEqual(["critical", "low", "alpha", "zeta"])
  })

  test("a stale result changes nothing and a failed load keeps the rows", () => {
    const ready = transition(initial, { type: "loaded", attempt: 1, items: [root()], available: true })
    const refreshed = transition(ready, { type: "refresh" })
    expect(transition(refreshed, { type: "loaded", attempt: 1, items: [], available: true })).toBe(refreshed)
    const failed = transition(refreshed, { type: "failed", attempt: 2, reason: "error" })
    expect(failed.type === "failed" && failed.items).toHaveLength(1)
  })

  test("polls only while a root is queued or running", () => {
    const ready = (items: Root[]) => transition(initial, { type: "loaded", attempt: 1, items, available: true })
    expect(selectPolling(ready([root({ status: "succeeded" })]))).toBe(false)
    expect(selectPolling(ready([root({ status: "queued" })]))).toBe(true)
  })

  test("one action runs at a time and a rejection carries its message", () => {
    const busy = transitionAction(idle, { type: "submit", action: { name: "scan", path: "/p" } })
    expect(transitionAction(busy, { type: "submit", action: { name: "add", path: "/q" } })).toBe(busy)
    const rejected = transitionAction(busy, { type: "rejected", attempt: 1, message: "queue full" })
    expect(rejected).toMatchObject({ type: "rejected", action: "scan", message: "queue full" })
    expect(transitionAction(rejected, { type: "dismiss" })).toBe(idle)
  })
})

// Validates: Requirements 6.7, 6.11, 6.12, 7, 34.2
describe("scan choice", () => {
  test("a default choice sends the forced body of Scan now and nothing else", () => {
    expect(scanBody("/p", defaultChoice)).toEqual({ directory: "/p", force: true })
  })
  test("only the options that apply are sent", () => {
    expect(scanBody("/p", { mode: "diff", ref: " origin/main ", baseline: " /b/base.json " })).toEqual({
      directory: "/p",
      force: true,
      mode: "diff",
      ref: "origin/main",
      baseline: "/b/base.json",
    })
    expect(scanBody("/p", { mode: "staged", ref: "stale", baseline: "" })).toEqual({ directory: "/p", force: true, mode: "staged" })
    expect(scanBody("/p", { mode: "incremental", ref: "", baseline: "" })).toEqual({
      directory: "/p",
      force: true,
      mode: "incremental",
    })
  })
  test("a diff scan needs a ref", () => {
    expect(choiceValid({ mode: "diff", ref: "  ", baseline: "" })).toBe(false)
    expect(choiceValid({ mode: "diff", ref: "main", baseline: "" })).toBe(true)
    expect(choiceValid({ mode: "staged", ref: "", baseline: "" })).toBe(true)
  })
  test("a partial scan is marked so its counts are not read as the whole project", () => {
    expect(isPartial(root({ partial: true, mode: "diff" }))).toBe(true)
    expect(isPartial(root())).toBe(false)
  })
})
