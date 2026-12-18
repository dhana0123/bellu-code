import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { RequestError } from "@bellucode/client";
import { afterEach, describe, expect, it } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { NewSession } from "../src/new-session/new-session";

afterEach(cleanup);

function mount(session: Record<string, unknown>) {
  const client = { session, subscribe: () => () => {} } as unknown as BelluClient;
  window.history.pushState({}, "", "/new-session");
  return render(() => (
    <AppEventsProvider client={client}>
      <Router>
        <Route path="/new-session" component={NewSession} />
        <Route path="/session/:id" component={() => <p>opened</p>} />
      </Router>
    </AppEventsProvider>
  ));
}

describe("NewSession screen", () => {
  it("renders a textarea in a card", () => {
    mount({ create: async () => ({ id: "x" }) });
    expect(document.querySelector("[data-component=card] textarea")).toBeTruthy();
  });

  it("shows the server message in an alert, keeps the text, and stops the shimmer", async () => {
    const body = { error: { code: "bad", message: "title rejected", retryable: false } };
    mount({ create: async () => { throw new RequestError("server", "op", 400, body); } });
    const box = screen.getByLabelText("Session title") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "keep me" } });
    fireEvent.click(screen.getByText("Create session"));
    await waitFor(() => expect(screen.getByText("title rejected")).toBeTruthy());
    expect(document.querySelector("[data-component=alert]")).toBeTruthy();
    expect(box.value).toBe("keep me");
    expect(document.querySelector(".text-shimmer")).toBeNull();
  });

  it("shimmers the logo while the request runs and sends the unchanged payload", async () => {
    let release: (v: { id: string }) => void = () => {};
    const calls: unknown[] = [];
    mount({
      create: (p: unknown) => {
        calls.push(p);
        return new Promise((r) => (release = r));
      },
    });
    fireEvent.input(screen.getByLabelText("Session title"), { target: { value: " Hi " } });
    fireEvent.click(screen.getByText("Create session"));
    await waitFor(() => expect(document.querySelector("[data-slot=logo].text-shimmer")).toBeTruthy());
    release({ id: "n1" });
    await waitFor(() => expect(screen.getByText("opened")).toBeTruthy());
    expect(calls).toEqual([{ title: "Hi" }]);
  });
});
