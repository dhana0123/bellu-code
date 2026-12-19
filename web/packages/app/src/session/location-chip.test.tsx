import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { createLocation, LocationChip, LocationNotice } from "./location-chip";

afterEach(cleanup);

const info = (over: Record<string, unknown> = {}) => ({ id: "s1", ...over });

function mount(session: Record<string, unknown>) {
  const client = {
    subscribe: () => () => {},
    worktree: { list: async () => ({ data: [{ branch: "feat/a", directory: "/work/proj-wt/feat-a" }] }) },
    session,
  } as unknown as BelluClient;
  function Both() {
    const state = createLocation(client, () => "s1");
    return (
      <>
        <LocationNotice state={state} />
        <LocationChip state={state} />
      </>
    );
  }
  return render(() => (
    <AppEventsProvider client={client}>
      <Both />
    </AppEventsProvider>
  ));
}

const chip = () => document.querySelector("[data-location-chip]") as HTMLElement;
async function openAndPick(directory: string) {
  fireEvent.keyDown(chip(), { key: "Enter" });
  const option = await waitFor(() => {
    const el = document.querySelector(`[data-location-option="${directory}"]`);
    expect(el).not.toBeNull();
    return el as HTMLElement;
  });
  option.focus();
  fireEvent.keyDown(option, { key: "Enter" });
  fireEvent.keyUp(option, { key: "Enter" });
}

describe("LocationChip", () => {
  it("labels the chip with the last two segments and the full path as tooltip", async () => {
    mount({ get: async () => info({ directory: "/home/u/code/proj" }) });
    await waitFor(() => expect(chip().textContent).toContain("code/proj"));
    expect(chip().getAttribute("title")).toBe("/home/u/code/proj");
  });

  it("calls session.directory from the worktree menu and updates the chip", async () => {
    const directory = vi.fn(async (_id: string, body: { directory: string }) => info({ directory: body.directory }));
    mount({ get: async () => info(), directory });
    await openAndPick("/work/proj-wt/feat-a");
    await waitFor(() => expect(directory).toHaveBeenCalledWith("s1", { directory: "/work/proj-wt/feat-a" }));
    await waitFor(() => expect(chip().textContent).toContain("proj-wt/feat-a"));
  });

  it("keeps the previous folder and shows an alert when the switch fails", async () => {
    const directory = vi.fn(async () => {
      throw new Error("denied");
    });
    mount({ get: async () => info({ directory: "/home/u/code/proj" }), directory });
    await waitFor(() => expect(chip().textContent).toContain("code/proj"));
    await openAndPick("/work/proj-wt/feat-a");
    await waitFor(() => expect(document.querySelector("[data-location-error]")).not.toBeNull());
    expect(chip().textContent).toContain("code/proj");
  });

  it("shows the missing-folder notice and resets to the project folder", async () => {
    const directory = vi.fn(async () => info());
    mount({ get: async () => info({ directory: "/gone/dir", directory_missing: true }), directory });
    const notice = await waitFor(() => {
      const el = document.querySelector("[data-location-missing]");
      expect(el).not.toBeNull();
      return el as HTMLElement;
    });
    expect(notice.textContent).toContain("/gone/dir");
    fireEvent.click(document.querySelector("[data-location-reset]")!);
    await waitFor(() => expect(directory).toHaveBeenCalledWith("s1", { directory: "" }));
    await waitFor(() => expect(document.querySelector("[data-location-missing]")).toBeNull());
  });

  it("falls back to the project folder when session.get is missing", async () => {
    mount({});
    expect(chip().textContent).toContain("Project folder");
    expect(document.querySelector("[data-location-missing]")).toBeNull();
  });
});
