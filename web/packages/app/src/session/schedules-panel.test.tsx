import type { Event, Schedule } from "@bellucode/client";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { SchedulesPanel } from "./schedules-panel";

afterEach(cleanup);

const sched = (over: Partial<Schedule>): Schedule => ({
  id: "sch_1", session_id: "s", name: "poll CI", when: { every: "1 hour" }, prompt: "check CI", status: "active",
  run_count: 0, check_count: 0, next_due: Date.now() + 30 * 60_000, time_created: 1, time_updated: 1, ...over,
});

function mount(api: Record<string, unknown>) {
  let emit: (e: Event) => void = () => {};
  const client = {
    subscribe: (o: { onEvent: (e: Event) => void }) => {
      emit = o.onEvent;
      return () => {};
    },
    schedule: api,
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <SchedulesPanel sessionId="s" />
    </AppEventsProvider>
  ));
  return { emit: (e: Event) => emit(e) };
}

describe("SchedulesPanel", () => {
  it("lists schedules with their next run and pauses one", async () => {
    const pause = vi.fn(async () => sched({ status: "paused" }));
    mount({ list: async () => ({ data: [sched({})] }), pause });
    await waitFor(() => expect(screen.getByText("poll CI")).toBeTruthy());
    expect(screen.getByText("every 1 hour")).toBeTruthy();
    expect(screen.getByText(/Next in 30m/)).toBeTruthy();
    fireEvent.click(screen.getByLabelText("Pause"));
    await waitFor(() => expect(pause).toHaveBeenCalledWith("sch_1"));
  });

  it("creates a schedule from the form and checks the input first", async () => {
    const create = vi.fn(async () => sched({}));
    const list = vi.fn(async () => ({ data: [] as Schedule[] }));
    mount({ list, create });
    await waitFor(() => expect(screen.getByText("No schedules yet.")).toBeTruthy());
    fireEvent.click(screen.getByText("Schedule"));
    fireEvent.submit(document.querySelector("[data-schedule-form]")!);
    expect(screen.getByRole("alert").textContent).toMatch(/when/);
    fireEvent.change(screen.getByLabelText("When"), { target: { value: "every" } });
    fireEvent.input(screen.getByLabelText("Time"), { target: { value: "2 hours" } });
    fireEvent.input(screen.getByLabelText("Prompt"), { target: { value: "  run the nightly checks " } });
    fireEvent.submit(document.querySelector("[data-schedule-form]")!);
    await waitFor(() =>
      expect(create).toHaveBeenCalledWith({ session_id: "s", when: { every: "2 hours" }, prompt: "run the nightly checks" }),
    );
  });

  it("creates an until schedule with a shell check and no time", async () => {
    const create = vi.fn(async () => sched({}));
    mount({ list: async () => ({ data: [] as Schedule[] }), create });
    await waitFor(() => expect(screen.getByText("No schedules yet.")).toBeTruthy());
    fireEvent.click(screen.getByText("Schedule"));
    fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "until" } });
    fireEvent.input(screen.getByLabelText("Check"), { target: { value: "gh run view --json status -q .status" } });
    fireEvent.input(screen.getByLabelText("Expected output"), { target: { value: "completed" } });
    fireEvent.input(screen.getByLabelText("Prompt"), { target: { value: "CI is done, look at the results" } });
    fireEvent.submit(document.querySelector("[data-schedule-form]")!);
    await waitFor(() =>
      expect(create).toHaveBeenCalledWith({
        session_id: "s",
        until: { run: "gh run view --json status -q .status", is: "completed" },
        prompt: "CI is done, look at the results",
      }),
    );
  });

  it("shows the condition and the last check output", async () => {
    mount({ list: async () => ({ data: [sched({ if: { run: "test -f ready" }, last_output: "waiting for build", last_outcome: "checked", check_count: 2 })] }) });
    await waitFor(() => expect(document.querySelector('[data-slot="schedule-condition"]')?.textContent).toBe(", if `test -f ready` passes"));
    expect(document.querySelector('[data-slot="schedule-output"]')?.textContent).toBe("waiting for build");
    expect(screen.getByText(/checked 2×, not yet/)).toBeTruthy();
  });

  it("follows schedule events of its session", async () => {
    const { emit } = mount({ list: async () => ({ data: [] as Schedule[] }) });
    await waitFor(() => expect(screen.getByText("No schedules yet.")).toBeTruthy());
    emit({ id: 1, type: "schedule.updated", data: { schedule: sched({ session_id: "other", name: "elsewhere" }) } } as unknown as Event);
    emit({ id: 2, type: "schedule.updated", data: { schedule: sched({ status: "done", run_count: 3 }) } } as unknown as Event);
    await waitFor(() => expect(screen.getByText("Done, ran 3 times")).toBeTruthy());
    expect(screen.queryByText("elsewhere")).toBeNull();
    emit({ id: 3, type: "schedule.deleted", data: { schedule_id: "sch_1", session_id: "s" } } as unknown as Event);
    await waitFor(() => expect(screen.getByText("No schedules yet.")).toBeTruthy());
  });
});
