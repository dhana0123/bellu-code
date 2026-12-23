import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider } from "../events/provider";
import { OnboardingPage } from "./onboarding";
import { SetupGate, SetupProvider } from "./gate";
import type { SetupStatus } from "./logic";
import type { SetupApi } from "./state";
const status = (over: Partial<SetupStatus> = {}): SetupStatus => ({
  steps: { provider: false, intel: false, project: false },
  done: 0,
  providers: 0,
  projects: 0,
  intel: { state: "signed_out", skipped: false },
  own_graph: false,
  finished: false,
  dismissed: false,
  source: { kind: "basic", label: "Basic" },
  online_lookups: false,
  ...over,
});
const ok = async () => ({});
const api = (s: SetupStatus): SetupApi => ({ status: async () => s, finish: ok, skipIntel: ok, dismiss: ok });
afterEach(cleanup);
describe("OnboardingPage", () => {
  it("shows the welcome page first, then one step per page with Skip on each", async () => {
    const client = {
      subscribe: () => () => {},
      project: { create: async () => ({}) },
      fs: { dirs: async () => ({ path: "/", dirs: [] }) },
      provider: { list: async () => ({ data: [] }) },
    } as never;
    render(() => (
      <AppEventsProvider client={client}>
        <SetupProvider api={api(status())}>
          <SetupGate onboarding={() => <OnboardingPage scans={{} as never} ownGraph={{} as never} settings={{ provider: { list: async () => ({ data: [] }) } } as never} />}>
            <div>app</div>
          </SetupGate>
        </SetupProvider>
      </AppEventsProvider>
    ));
    await screen.findByText("Build Secure Projects");
    screen.getByText("Security-first code generation AI agent");
    expect(document.querySelectorAll("[data-step]").length).toBe(0);
    screen.getByText("Skip");
    fireEvent.click(screen.getByText("Get started"));
    screen.getByText("0 of 3");
    screen.getByText("Required");
    expect(document.querySelectorAll("[data-step]").length).toBe(1);
    expect((screen.getByText("Next").closest("button") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByText("Skip"));
    expect(document.querySelector('[data-step="2"]')).not.toBeNull();
    fireEvent.click(screen.getByText("Back"));
    expect(document.querySelector('[data-step="1"]')).not.toBeNull();
  });

  const intelApi = (over: Record<string, unknown> = {}) => ({
    status: async () => ({ state: "disconnected", connected: false, email: "", name: "", intelUrl: "", keyLast4: "" }),
    connect: { start: vi.fn(async () => ({ url: "http://x/auth" })) },
    device: {
      start: async () => ({ expiresIn: 600, interval: 5, userCode: "ABCD-1234", verificationUri: "u", verificationUriComplete: "uc" }),
      poll: async () => ({ result: "pending" }),
    },
    disconnect: async () => ({ upstreamRevoked: true }),
    ...over,
  });
  async function mount(opts: { status?: Partial<SetupStatus>; api?: Partial<SetupApi>; scans?: Record<string, unknown> } = {}) {
    const client = {
      subscribe: () => () => {},
      project: { create: vi.fn(async ({ path }: { path: string }) => ({ root: path })) },
      fs: { dirs: async () => ({ path: "/proj", dirs: [] }) },
      provider: { list: async () => ({ data: [] }) },
    };
    const setupApi = { ...api(status({ providers: 1, steps: { provider: true, intel: false, project: false }, ...opts.status })), ...opts.api };
    const scans = { intel: intelApi(), startProject: vi.fn(async () => ({ type: "started" })), ...opts.scans };
    render(() => (
      <AppEventsProvider client={client as never}>
        <SetupProvider api={setupApi}>
          <SetupGate onboarding={() => <OnboardingPage scans={scans as never} ownGraph={{} as never} settings={{ provider: { list: async () => ({ data: [] }) } } as never} />}>
            <div>app</div>
          </SetupGate>
        </SetupProvider>
      </AppEventsProvider>
    ));
    await screen.findByText("Build Secure Projects");
    return { client, scans, setupApi };
  }
  const click = (text: string) => fireEvent.click(screen.getByText(text));
  /** From the welcome page to the Intel step (a provider is connected in `mount`). */
  const toIntel = () => {
    click("Get started");
    click("Next");
  };
  it("orders the welcome page: logo, title, subtitle", async () => {
    await mount();
    const welcome = document.querySelector('[data-part="welcome"]')!;
    const kids = Array.from(welcome.children);
    expect(kids.length).toBe(3);
    expect(kids[0].tagName).not.toBe("H1");
    expect(kids[1].textContent).toBe("Build Secure Projects");
    expect(kids[2].textContent).toBe("Security-first code generation AI agent");
  });
  it("Skip opens the warning with Sign in and Skip anyway", async () => {
    await mount();
    toIntel();
    expect(screen.queryByText("Skip anyway")).toBeNull();
    fireEvent.click(screen.getByText("Skip"));
    screen.getByText("Sign in");
    screen.getByText("Skip anyway");
  });
  it("Skip anyway calls skipIntel and step 2 shows done", async () => {
    const skipIntel = vi.fn(async () => ({}));
    let skipped = false;
    const s = status({ providers: 1, steps: { provider: true, intel: false, project: false } });
    await mount({
      api: {
        skipIntel: async () => {
          skipped = true;
          return skipIntel();
        },
        status: async () => (skipped ? { ...s, steps: { ...s.steps, intel: true }, intel: { state: "signed_out", skipped: true } } : s),
      },
    });
    toIntel();
    fireEvent.click(screen.getByText("Skip"));
    fireEvent.click(screen.getByText("Skip anyway"));
    await waitFor(() => expect(skipIntel).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByText("Skip anyway")).toBeNull());
    await waitFor(() => expect(document.querySelector('[data-step="3"]')).not.toBeNull());
    screen.getByText("2 of 3");
  });
  it("Finish becomes enabled and the hint disappears once a provider connects", async () => {
    let connected = false;
    const none = status();
    const yes = status({ providers: 1, steps: { provider: true, intel: false, project: false } });
    await mount({ status: none, api: { status: async () => (connected ? yes : none) } });
    click("Get started");
    screen.getByText("0 of 3");
    expect((screen.getByText("Next").closest("button") as HTMLButtonElement).disabled).toBe(true);
    expect(document.querySelector('[data-step="1"]')!.getAttribute("data-done")).toBe("false");
    // Skip every page to reach Finish without a provider.
    click("Skip");
    click("Skip");
    click("Skip anyway");
    await screen.findByText("Scan it now");
    expect((screen.getByText("Finish") as HTMLButtonElement).disabled).toBe(true);
    screen.getByText(/Connect a model provider to finish/);
    connected = true;
    // The page polls while mounted; the next poll returns the connected status.
    await waitFor(() => expect((screen.getByText("Finish") as HTMLButtonElement).disabled).toBe(false), { timeout: 5000 });
    expect(screen.queryByText(/Connect a model provider to finish/)).toBeNull();
    screen.getByText("1 of 3");
  });
  it("Sign in in the warning starts the Intel sign-in", async () => {
    const popup = vi.spyOn(window, "open").mockReturnValue({ close() {} } as never);
    const { scans } = await mount();
    toIntel();
    fireEvent.click(screen.getByText("Skip"));
    fireEvent.click(screen.getByText("Sign in"));
    await waitFor(() => expect(scans.intel.connect.start).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(popup).toHaveBeenCalled());
    expect(screen.queryByText("Skip anyway")).toBeNull();
    popup.mockRestore();
  });
  it("shows the device code when the popup is blocked", async () => {
    const popup = vi.spyOn(window, "open").mockReturnValue(null);
    await mount();
    toIntel();
    fireEvent.click(await screen.findByRole("button", { name: "Sign in to Bellu Intel" }));
    await screen.findByText("ABCD-1234");
    popup.mockRestore();
  });
  it("Finish failure shows an error, keeps the page and leaves Finish enabled", async () => {
    await mount({
      api: {
        finish: async () => {
          throw new Error("boom");
        },
      },
    });
    toIntel();
    click("Skip");
    click("Skip anyway");
    await screen.findByText("Scan it now");
    fireEvent.click(screen.getByText("Finish"));
    await screen.findByText("Could not finish setup. Try again.");
    screen.getByText("Scan it now");
    expect((screen.getByText("Finish") as HTMLButtonElement).disabled).toBe(false);
  });
  it("Finish with a project and Scan it now starts the project scan", async () => {
    const { client, scans } = await mount();
    toIntel();
    click("Skip");
    click("Skip anyway");
    const use = await screen.findByText("Use this folder");
    await waitFor(() => expect((use as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(use);
    await waitFor(() => expect(client.project.create).toHaveBeenCalledWith({ path: "/proj" }));
    await screen.findByText("Use a different folder");
    await waitFor(() => expect((screen.getByRole("checkbox") as HTMLInputElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole("checkbox"));
    fireEvent.click(screen.getByText("Finish"));
    await waitFor(() => expect(scans.startProject).toHaveBeenCalledWith({ directory: "/proj", force: false }));
  });
});
