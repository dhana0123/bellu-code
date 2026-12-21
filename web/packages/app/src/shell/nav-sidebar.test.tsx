import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SetupProvider } from "../setup/gate";
import type { SetupStatus } from "../setup/logic";
import type { SetupApi } from "../setup/state";
import type { IntelState } from "../scanners/intel";
import { AccountRow, emailInitials, GettingStarted, ringOffset } from "./nav-sidebar";

afterEach(cleanup);

const status = (steps: SetupStatus["steps"], intel: SetupStatus["intel"] = { state: "signed_out", skipped: false }): SetupStatus => ({
  steps,
  done: Object.values(steps).filter(Boolean).length,
  providers: steps.provider ? 1 : 0,
  projects: steps.project ? 1 : 0,
  intel,
  own_graph: false,
  finished: false,
  dismissed: false,
  source: { kind: "basic", label: "Basic" },
  online_lookups: false,
});

const api = (s: SetupStatus): SetupApi => ({
  status: async () => s,
  finish: async () => ({}),
  skipIntel: async () => ({}),
  dismiss: async () => ({}),
});

function mount(s: SetupStatus | null, ui: () => unknown) {
  const Page = () => {
    return <>{ui() as never}</>;
  };
  const Wrapped = () => {
    return s ? (
      <SetupProviderLoaded status={s}>
        <Page />
      </SetupProviderLoaded>
    ) : (
      <Page />
    );
  };
  render(() => (
    <MemoryRouter>
      <Route path="/" component={Wrapped} />
    </MemoryRouter>
  ));
}

import { useSetup } from "../setup/gate";
import { onMount, type JSX } from "solid-js";
function SetupProviderLoaded(props: { status: SetupStatus; children: JSX.Element }) {
  const Loader = () => {
    onMount(() => void useSetup().load());
    return null;
  };
  return (
    <SetupProvider api={api(props.status)}>
      <Loader />
      {props.children}
    </SetupProvider>
  );
}

describe("GettingStarted", () => {
  it("is hidden without a provider and while loading", () => {
    mount(null, () => <GettingStarted />);
    expect(document.querySelector("[data-getting-started]")).toBeNull();
  });

  it("shows only the provider step first, with the real count", async () => {
    mount(status({ provider: false, intel: false, project: false }), () => <GettingStarted />);
    await waitFor(() => expect(screen.getByText("Connect a provider")).toBeTruthy());
    expect(screen.getByText("0 of 2")).toBeTruthy();
    expect(screen.queryByText("Select a project")).toBeNull();
  });
  it("never shows a Bellu Intel step, since Sign in lives in the account row", async () => {
    mount(status({ provider: true, intel: false, project: false }), () => <GettingStarted />);
    await waitFor(() => screen.getByText("Select a project"));
    expect(screen.queryByText("Connect Bellu Intel")).toBeNull();
    expect(screen.queryByText("Sign in")).toBeNull();
  });
  it("shows Select a project second and calls the add action", async () => {
    const add = vi.fn();
    mount(status({ provider: true, intel: false, project: false }), () => <GettingStarted onAddProject={add} />);
    await waitFor(() => screen.getByText("Select a project"));
    expect(screen.getByText("1 of 2")).toBeTruthy();
    fireEvent.click(screen.getByText("Select a project"));
    expect(add).toHaveBeenCalled();
  });
  it("is hidden once a provider and a project exist, signed in or not", async () => {
    mount(status({ provider: true, intel: false, project: true }), () => <GettingStarted />);
    await new Promise((r) => setTimeout(r, 20));
    expect(document.querySelector("[data-getting-started]")).toBeNull();
  });
  it("is hidden when loading the setup state failed", async () => {
    const failing: SetupApi = { ...api(status({ provider: false, intel: false, project: false })), status: async () => Promise.reject(new Error("boom")) };
    const Loader = () => {
      onMount(() => void useSetup().load());
      return null;
    };
    render(() => (
      <MemoryRouter>
        <Route
          path="/"
          component={() => (
            <SetupProvider api={failing}>
              <Loader />
              <GettingStarted />
            </SetupProvider>
          )}
        />
      </MemoryRouter>
    ));
    await new Promise((r) => setTimeout(r, 30));
    expect(document.querySelector("[data-getting-started]")).toBeNull();
  });

  it("computes the ring offset from the done count", () => {
    expect(ringOffset(0)).toBeCloseTo(37.7);
    expect(ringOffset(2)).toBeCloseTo(0);
    expect(ringOffset(1)).toBeCloseTo(18.85, 1);
    expect(ringOffset(1, 3)).toBeCloseTo(25.13, 1);
  });
});

describe("AccountRow", () => {
  it("shows Sign in instead of a name when not signed in, and starts the Intel sign-in", () => {
    const signIn = vi.fn(async () => undefined);
    const [state] = createSignal<IntelState>({ type: "disconnected" });
    mount(null, () => <AccountRow createIntel={() => ({ state, signIn, dispose: () => undefined })} />);
    expect(screen.queryByText("Bellu Code")).toBeNull();
    expect(document.querySelector("[data-slot=account-name]")).toBeNull();
    fireEvent.click(screen.getByText("Sign in"));
    expect(signIn).toHaveBeenCalledTimes(1);
  });
  it("shows the device code above the row when the sign-in falls back to it", async () => {
    const [state] = createSignal<IntelState>({ type: "device", userCode: "QRST-5678", uri: "https://x.test/d", expiresAt: 1 });
    mount(null, () => <AccountRow createIntel={() => ({ state, signIn: async () => undefined, dispose: () => undefined })} />);
    fireEvent.click(screen.getByText("Sign in"));
    await waitFor(() => expect(screen.getByText("QRST-5678")).toBeTruthy());
  });

  it("shows the Intel email, truncated with a title, and its initials", async () => {
    mount(status({ provider: true, intel: true, project: false }, { state: "connected", email: "ada.lovelace@example.com", skipped: false }), () => <AccountRow />);
    const name = await waitFor(() => {
      const el = document.querySelector<HTMLElement>("[data-slot=account-name]")!;
      expect(el.textContent).toBe("ada.lovelace@example.com");
      return el;
    });
    expect(name.getAttribute("title")).toBe("ada.lovelace@example.com");
    expect(name.className).toContain("truncate");
    expect(screen.getByText("AD")).toBeTruthy();
  });

  it("derives initials from the email", () => {
    expect(emailInitials("x@y.z")).toBe("X");
    expect(emailInitials("+@y.z")).toBe("BC");
  });
});
