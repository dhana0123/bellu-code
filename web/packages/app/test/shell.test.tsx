import { fireEvent, render, screen } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { describe, expect, it, vi } from "vitest";
import { ThemeProvider } from "@bellucode/ui";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { NAV_ITEMS, SECURITY_NAV_ITEMS } from "../src/shell/nav";
import { Shell } from "../src/shell/shell";

function fakeClient() {
  const close = vi.fn();
  const subscribe = vi.fn(() => close);
  const session = { list: vi.fn(async () => ({ data: [{ id: "s1", project_id: "prj_1", title: "First chat", time_updated: 1 }] })) };
  const project = { list: vi.fn(async () => ({ data: [{ id: "prj_1", name: "Alpha", root: "/work/alpha", color: "", current: true, git: false, last_used: 0, time_created: 1 }] })) };
  return { client: { subscribe, session, project } as unknown as BelluClient, subscribe, close };
}

describe("shell", () => {
  it("renders every nav link and holds a single subscribe() connection", async () => {
    const { client, subscribe, close } = fakeClient();
    const { unmount } = render(() => (
      <ThemeProvider>
        <AppEventsProvider client={client}>
          <MemoryRouter root={Shell}>
            <Route path="/" component={() => <p>home screen</p>} />
          </MemoryRouter>
        </AppEventsProvider>
      </ThemeProvider>
    ));
    // Primary links keep their data-nav anchors; New session opens Home, whose composer starts a session.
    for (const item of NAV_ITEMS) expect(document.querySelector(`[data-nav="${item.path}"]`)).toBeTruthy();
    expect(screen.getByText("New session")).toBeTruthy();
    // The Security group expands to its child links.
    fireEvent.click(screen.getByText("Security"));
    for (const item of SECURITY_NAV_ITEMS) {
      expect(screen.getByText(item.label)).toBeTruthy();
      expect(document.querySelector(`[data-nav="${item.path}"]`)).toBeTruthy();
    }
    expect(screen.getByLabelText("Settings")).toBeTruthy();
    expect(document.querySelector('[data-nav="/settings/general"]')).toBeTruthy();
    expect(await screen.findByText("First chat")).toBeTruthy();
    expect(screen.getByText("Alpha")).toBeTruthy();
    expect(document.querySelector("[data-slot=account-sign-in]")?.textContent).toBe("Sign in");
    expect(screen.getByText("home screen")).toBeTruthy();
    expect(subscribe).toHaveBeenCalledTimes(1);
    unmount();
    expect(close).toHaveBeenCalledTimes(1);
  });
});
