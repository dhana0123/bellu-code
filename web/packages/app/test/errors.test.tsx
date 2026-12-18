import { render, screen } from "@solidjs/testing-library";
import { RequestError } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { createRequester } from "@bellucode/client";
import { describeError, ScreenError } from "../src/shell/errors";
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

describe("describeError", () => {
  const fail = async (status: number, statusText: string, payload: string) => {
    const requester = createRequester({
      baseUrl: "",
      fetch: (async () => new Response(payload, { status, statusText })) as typeof fetch,
    });
    try {
      await requester({ method: "POST", path: "/x", operation: "op" } as never);
    } catch (e) {
      return describeError(e);
    }
    return "";
  };
  it("shows the server message for a 400 with an envelope body", async () => {
    expect(await fail(400, "Bad Request", JSON.stringify(body("title is required")))).toBe("title is required");
  });
  it("shows the server message for a flat body", async () => {
    expect(await fail(400, "Bad Request", JSON.stringify({ message: "bad limit", code: "invalid_request" }))).toBe("bad limit");
  });
  it("falls back to the status text when the body has no message", async () => {
    expect(await fail(400, "Bad Request", "")).toBe("Bad Request");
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
