import { describe, expect, it } from "vitest";
import { afterFailedConnect, failureMessage } from "./connection-form";

describe("afterFailedConnect", () => {
  it("clears secret fields and keeps the others (array form)", () => {
    const input = [
      { name: "url", value: "https://x", secret: false },
      { name: "key", value: "s3cret", secret: true },
    ];
    const out = afterFailedConnect(input, new Error("bad key"));
    expect(out.fields).toEqual([
      { name: "url", value: "https://x", secret: false },
      { name: "key", value: "", secret: true },
    ]);
    expect(out.message).toBe("bad key");
    expect(input[1].value).toBe("s3cret");
  });

  it("clears secret fields and keeps the others (record form)", () => {
    const out = afterFailedConnect({ org: { value: "acme", secret: false }, token: { value: "t", secret: true } }, "nope");
    expect(out.fields).toEqual({ org: { value: "acme", secret: false }, token: { value: "", secret: true } });
    expect(out.message).toBe("nope");
  });
});

describe("failureMessage", () => {
  it("prefers a server body message, then Error message, then a default", () => {
    expect(failureMessage({ body: { error: { message: "denied" } }, message: "x" })).toBe("denied");
    expect(failureMessage(new Error("boom"))).toBe("boom");
    expect(failureMessage(undefined)).toBe("The connection failed.");
    expect(failureMessage("  ")).toBe("The connection failed.");
  });
});
