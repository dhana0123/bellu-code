import { render, screen } from "@solidjs/testing-library";
import { RequestError } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { ScreenError } from "../src/shell/errors";
import { resolveLink } from "../src/shell/links";

const body = (message: string) => ({ error: { code: "x", message, retryable: false } });

describe("ScreenError", () => {
  it("keeps children and shows a banner on a request failure", () => {
    render(() => (
      <ScreenError error={new RequestError("server", "op", 500, body("boom"))}>
        <input value="draft" aria-label="draft" />
      </ScreenError>
    ));
    expect(screen.getByText("boom")).toBeTruthy();
    expect((screen.getByLabelText("draft") as HTMLInputElement).value).toBe("draft");
  });

  it("shows the unreachable state and keeps children on network failure", () => {
    render(() => (
      <ScreenError error={new RequestError("network", "op", 0, body("x"))}>
        <p>last data</p>
      </ScreenError>
    ));
    expect(screen.getByText("The Bellu server is unreachable.")).toBeTruthy();
    expect(screen.getByText("last data")).toBeTruthy();
  });
});

describe("resolveLink", () => {
  it("uses the server-provided target", () => {
    expect(resolveLink({ console: "https://c.example" }, "console")).toEqual({
      configured: true,
      url: "https://c.example",
    });
  });
  it("names the setting when unset", () => {
    const r = resolveLink({}, "account");
    expect(r.configured).toBe(false);
    expect(!r.configured && r.message).toContain("endpoints.account");
    expect(resolveLink(undefined, "console").configured).toBe(false);
  });
});
