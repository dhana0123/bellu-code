import type { Schedule } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { applyScheduleEvent, buildCondition, buildWhen, describeCondition, describeWhen, scheduleLine, sortSchedules, untilText } from "./schedule";

const sched = (over: Partial<Schedule>): Schedule => ({
  id: "sch_1", session_id: "s", when: { every: "1 hour" }, prompt: "check", status: "active",
  run_count: 0, check_count: 0, time_created: 1, time_updated: 1, ...over,
});

describe("schedule logic", () => {
  it("builds the when of each kind and reports problems", () => {
    expect(buildWhen("every", " 1 hour ")).toEqual({ every: "1 hour" });
    expect(buildWhen("cron", "0 9 * * 1-5", "Asia/Kolkata")).toEqual({ cron: "0 9 * * 1-5", tz: "Asia/Kolkata" });
    expect(buildWhen("cron", "@daily")).toEqual({ cron: "@daily" });
    expect(buildWhen("in", "")).toMatch(/when/);
    expect(buildWhen("cron", "0 9 *")).toMatch(/five fields/);
  });
  it("describes when and the time left", () => {
    expect(describeWhen({ in: "5 minutes" })).toBe("in 5 minutes");
    expect(describeWhen({ cron: "@daily", tz: "UTC" })).toBe("cron @daily (UTC)");
    expect(untilText(1000, 2000)).toBe("now");
    expect(untilText(61_000, 1000)).toBe("in 1m");
    expect(untilText(3 * 3600_000, 0)).toBe("in 3h");
    expect(untilText(72 * 3600_000, 0)).toBe("in 3d");
  });
  it("writes one status line", () => {
    expect(scheduleLine(sched({ next_due: 5 * 60_000, remaining: 2 }), 0)).toBe("Next in 5m, 2 left");
    expect(scheduleLine(sched({ status: "paused" }), 0)).toBe("Paused");
    expect(scheduleLine(sched({ status: "done", run_count: 1 }), 0)).toBe("Done, ran once");
    expect(scheduleLine(sched({ next_due: 60_000, last_outcome: "failed", last_error: "busy" }), 0)).toBe("Next in 1m · last run failed: busy");
  });
  it("builds and describes conditions", () => {
    expect(buildCondition("run", " test -f done ")).toEqual({ run: "test -f done" });
    expect(buildCondition("run", "gh run view", " success ")).toEqual({ run: "gh run view", is: "success" });
    expect(buildCondition("code", "return true")).toEqual({ code: "return true" });
    expect(buildCondition("run", " ")).toMatch(/command/);
    expect(describeCondition({ until: { run: "test -f done" } })).toBe("until `test -f done` passes");
    expect(describeCondition({ if: { run: "gh run view", is: "success" } })).toBe("if `gh run view` prints success");
    expect(describeCondition({ if: { code: "x" } })).toBe("if the code check passes");
    expect(describeCondition({})).toBe("");
    expect(scheduleLine(sched({ next_due: 60_000, last_outcome: "checked", check_count: 4 }), 0)).toBe("Next in 1m · checked 4×, not yet");
    expect(scheduleLine(sched({ status: "done", last_outcome: "expired" }), 0)).toBe("Ended before its condition passed");
  });
  it("sorts open schedules by next run before done ones", () => {
    const list = [sched({ id: "a", status: "done" }), sched({ id: "b", next_due: 9 }), sched({ id: "c", next_due: 3 })];
    expect(sortSchedules(list).map((s) => s.id)).toEqual(["c", "b", "a"]);
  });
  it("applies events of its session only", () => {
    const a = sched({ id: "a" });
    expect(applyScheduleEvent([], "s", { type: "schedule.updated", data: { schedule: a } })).toEqual([a]);
    const paused = { ...a, status: "paused" as const };
    expect(applyScheduleEvent([a], "s", { type: "schedule.updated", data: { schedule: paused } })).toEqual([paused]);
    expect(applyScheduleEvent([a], "s", { type: "schedule.deleted", data: { schedule_id: "a", session_id: "s" } })).toEqual([]);
    expect(applyScheduleEvent([a], "other", { type: "schedule.updated", data: { schedule: a } })).toBeNull();
    expect(applyScheduleEvent([a], "s", { type: "session.updated", data: {} })).toBeNull();
  });
});
