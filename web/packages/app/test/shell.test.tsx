import { render, screen } from "@solidjs/testing-library";
import { MemoryRouter, Route } from "@solidjs/router";
import { describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { NAV_ITEMS, SECURITY_NAV_ITEMS } from "../src/shell/nav";
import { Shell } from "../src/shell/shell";

function fakeClient() {
  const close = vi.fn();
  const subscribe = vi.fn(() => close);
  return { client: { subscribe } as unknown as BelluClient, subscribe, close };
}

describe("shell", () => {
  it("renders every nav link and holds a single subscribe() connection", () => {
    const { client, subscribe, close } = fakeClient();
    const { unmount } = render(() => (
      <AppEventsProvider client={client}>
        <MemoryRouter root={Shell}>
          <Route path="/" component={() => <p>home screen</p>} />
        </MemoryRouter>
      </AppEventsProvider>
    ));
    for (const item of [...NAV_ITEMS, ...SECURITY_NAV_ITEMS]) {
      expect(screen.getByText(item.label)).toBeTruthy();
    }
    expect(screen.getByText("home screen")).toBeTruthy();
    expect(subscribe).toHaveBeenCalledTimes(1);
    unmount();
    expect(close).toHaveBeenCalledTimes(1);
  });
});
