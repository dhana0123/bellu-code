import type { IntelApi, IntelloginStatus } from "@bellucode/client";
import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { createIntelState } from "../src/scanners/intel";
import { IntelBanner, REVOKED_MESSAGE } from "../src/scanners/intel-banner";
import { ScannersPage } from "../src/scanners/page";
import { ShellDataProvider } from "../src/shell/shell-data";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const status = (state: string, connected = false): IntelloginStatus => ({
  state,
  connected,
  email: connected ? "ana@example.com" : "",
  name: "",
  intelUrl: "",
  keyLast4: "",
});

/** Timers that only run when the test fires them. */
function manualTimers() {
  const queue: (() => void)[] = [];
  return {
    timers: {
      setTimeout: (fn: () => void) => {
        queue.push(fn);
        return fn;
      },
      clearTimeout: (h: unknown) => {
        const i = queue.indexOf(h as () => void);
        if (i >= 0) queue.splice(i, 1);
      },
    },
    fire: async () => {
      const fn = queue.shift();
      fn?.();
      await new Promise((r) => setTimeout(r, 0));
    },
  };
}

function fakeApi(over: Partial<IntelApi> = {}): IntelApi {
  return {
    status: vi.fn(async () => status("disconnected")),
    connect: { start: vi.fn(async () => ({ url: "http://x/authorize" })) },
    device: {
      start: vi.fn(async () => ({
        expiresIn: 600,
        interval: 5,
        userCode: "WXYZ-1234",
        verificationUri: "http://x/device",
        verificationUriComplete: "http://x/device?c=WXYZ-1234",
      })),
      poll: vi.fn(async () => ({ result: "pending" })),
    },
    disconnect: vi.fn(async () => ({ upstreamRevoked: true })),
    ...over,
  };
}

async function mountBanner(over: Partial<IntelApi> = {}, popup: () => unknown = () => ({ close() {} })) {
  const api = fakeApi(over);
  const t = manualTimers();
  const intel = createIntelState({ intel: api }, {
    timers: t.timers,
    openPopup: popup as never,
    listen: () => () => {},
    apiOrigin: "http://127.0.0.1:9",
    appOrigin: "http://localhost:1",
  });
  render(() => <IntelBanner intel={intel} />);
  await intel.load();
  return { api, intel, fire: t.fire };
}

const banner = () => document.querySelector("[data-part='intel']") as HTMLElement;
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

describe("IntelBanner", () => {
  it("shows the sign-in button and the code option while disconnected", async () => {
    await mountBanner();
    expect(banner().getAttribute("data-state")).toBe("disconnected");
    expect(screen.getByRole("button", { name: "Sign in to Bellu Intel" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Use a code instead" })).toBeTruthy();
    expect(screen.queryByText(REVOKED_MESSAGE)).toBeNull();
  });

  it("shows the revoked message with the sign-in actions", async () => {
    await mountBanner({ status: async () => status("revoked") });
    expect(screen.getByText(REVOKED_MESSAGE)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Sign in to Bellu Intel" })).toBeTruthy();
  });

  it("opens the popup and waits while the sign-in is pending", async () => {
    const popup = vi.fn(() => ({ close() {} }));
    const { api } = await mountBanner({}, popup);
    click("Sign in to Bellu Intel");
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("popup"));
    expect(popup).toHaveBeenCalledWith("http://x/authorize");
    expect(api.device.start).not.toHaveBeenCalled();
    expect(screen.getByText("Waiting for sign-in…")).toBeTruthy();
  });

  it("switches to connected when the status poll reports the account", async () => {
    const { api, fire } = await mountBanner();
    click("Sign in to Bellu Intel");
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("popup"));
    (api.status as ReturnType<typeof vi.fn>).mockResolvedValue(status("connected", true));
    await fire();
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("connected"));
    expect(screen.getByText("Connected to Bellu Intel as ana@example.com")).toBeTruthy();
  });

  it("falls back to the code flow when the popup is blocked", async () => {
    const { api } = await mountBanner({}, () => null);
    click("Sign in to Bellu Intel");
    expect(await screen.findByText("WXYZ-1234")).toBeTruthy();
    expect(api.device.start).toHaveBeenCalledTimes(1);
    expect(banner().getAttribute("data-state")).toBe("device");
  });

  it("falls back to the code flow when start answers callback_unreachable", async () => {
    const err = Object.assign(new Error("x"), { body: { error: { code: "callback_unreachable" } } });
    await mountBanner({ connect: { start: async () => Promise.reject(err) } });
    click("Sign in to Bellu Intel");
    expect(await screen.findByText("WXYZ-1234")).toBeTruthy();
  });

  it("shows the code, the verification link and Cancel for a pending device flow", async () => {
    await mountBanner();
    click("Use a code instead");
    expect(await screen.findByText("WXYZ-1234")).toBeTruthy();
    const link = screen.getByRole("link", { name: "the verification page" }) as HTMLAnchorElement;
    expect(link.getAttribute("href")).toBe("http://x/device?c=WXYZ-1234");
    click("Cancel");
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("disconnected"));
  });

  it("shows the email and Disconnect while connected, and returns to sign-in after Disconnect", async () => {
    const { api } = await mountBanner({ status: async () => status("connected", true) });
    expect(screen.getByText("Connected to Bellu Intel as ana@example.com")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Sign in to Bellu Intel" })).toBeNull();
    click("Disconnect");
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("disconnected"));
    expect(api.disconnect).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Sign in to Bellu Intel" })).toBeTruthy();
  });

  it.each([
    ["denied", "Sign-in was denied."],
    ["expired", "The sign-in expired. Try again."],
  ])("shows the reason and the sign-in button again when the code flow ends %s", async (result, text) => {
    const poll = vi.fn(async () => ({ result }));
    const { fire } = await mountBanner({ device: { start: fakeApi().device.start, poll } });
    click("Use a code instead");
    await screen.findByText("WXYZ-1234");
    await fire();
    await waitFor(() => expect(banner().getAttribute("data-state")).toBe("failed"));
    expect(screen.getByText(text)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Sign in to Bellu Intel" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Use a code instead" })).toBeTruthy();
  });
});

describe("Scanners page and the Basic banner", () => {
  const CVE = { dbInstalled: false, dataAgeHours: 3, stale: false, staleLimitHours: 48 };
  function mountPage(intelStatus: IntelloginStatus, kind: string) {
    const api = {
      scanners: async () => ({ items: [] }),
      roots: async () => ({ items: [] }),
      startProject: async () => ({ scanId: "s" }),
      cveStatus: async () => CVE,
      intel: fakeApi({ status: async () => intelStatus }),
    };
    const vuln = { source: async () => ({ kind, label: kind === "basic" ? "Basic · OSV" : "Bellu Intel" }) };
    const client = {
      subscribe: () => () => {},
      session: { list: async () => ({ data: [] }) },
      project: { list: async () => ({ data: [] }) },
    } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ShellDataProvider>
          <MemoryRouter>
            <Route path="/" component={() => <ScannersPage api={api as never} vulnApi={vuln} listen={() => () => {}} />} />
          </MemoryRouter>
        </ShellDataProvider>
      </AppEventsProvider>
    ));
  }
  const basicBanner = () => document.querySelector("[data-part='intel'] [data-part='basic-note']");
  it("explains the Basic source inside the one Intel strip while disconnected, and drops it once hosted", async () => {
    mountPage(status("disconnected"), "basic");
    await waitFor(() => expect(basicBanner()).toBeTruthy());
    expect(screen.getByText("Basic · OSV")).toBeTruthy();
    expect(banner().getAttribute("data-state")).toBe("disconnected");
    expect(document.querySelectorAll("[data-part='intel'], [data-part='basic-strip']").length).toBe(1);
    expect(screen.queryByText(/No CVE database installed/)).toBeNull();
    cleanup();
    mountPage(status("connected", true), "hosted");
    await waitFor(() => expect(banner()?.getAttribute("data-state")).toBe("connected"));
    expect(basicBanner()).toBeNull();
    expect(screen.queryByText("Basic · OSV")).toBeNull();
  });
});
