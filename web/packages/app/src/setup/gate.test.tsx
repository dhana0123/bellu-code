import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import { SetupGate, SetupProvider } from "./gate";
import type { SetupStatus } from "./logic";
import type { SetupApi } from "./state";
import type { JSX } from "solid-js";

const status = (over: Partial<SetupStatus> = {}): SetupStatus => ({
  steps: { provider: true, intel: false, project: false },
  done: 1,
  providers: 1,
  projects: 0,
  intel: { state: "signed_out", skipped: false },
  own_graph: false,
  finished: true,
  dismissed: false,
  source: { kind: "basic", label: "Basic" },
  online_lookups: false,
  ...over,
});

function api(status: () => Promise<SetupStatus>): SetupApi {
  const ok = async () => ({});
  return { status, finish: ok, skipIntel: ok, dismiss: ok };
}

const mount = (a: SetupApi, onboarding?: () => JSX.Element) =>
  render(() => (
    <SetupProvider api={a}>
      <SetupGate onboarding={onboarding}>
        <div>app</div>
      </SetupGate>
    </SetupProvider>
  ));

afterEach(cleanup);

describe("SetupGate", () => {
  it("shows the splash while loading", () => {
    const { container } = mount(api(() => new Promise(() => {})));
    expect(container.querySelector("[data-setup-splash]")).not.toBeNull();
    expect(screen.queryByText("app")).toBeNull();
  });

  it("shows the error view, and Retry returns to the splash then the app", async () => {
    let calls = 0;
    let release: (s: SetupStatus) => void = () => {};
    const { container } = mount(
      api(() => {
        calls++;
        if (calls === 1) return Promise.reject(new Error("down"));
        return new Promise((r) => (release = r));
      }),
    );
    await screen.findByText("Could not load setup state.");
    fireEvent.click(screen.getByText("Retry"));
    await waitFor(() => expect(container.querySelector("[data-setup-splash]")).not.toBeNull());
    release(status());
    await screen.findByText("app");
  });

  it("renders children when ready and gate is home", async () => {
    mount(api(async () => status()));
    await screen.findByText("app");
  });

  it("renders the onboarding slot when gate is onboarding", async () => {
    mount(api(async () => status({ providers: 0 })), () => <div>onboarding</div>);
    await screen.findByText("onboarding");
    expect(screen.queryByText("app")).toBeNull();
  });
});
