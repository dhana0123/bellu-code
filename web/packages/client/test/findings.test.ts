import { describe, expect, it } from "vitest";
import { createFindingsApi } from "../src/findings";
import type { RequestSpec } from "../src/gen/operations";

function capture() {
  const specs: RequestSpec<unknown>[] = [];
  const request = (async (spec: RequestSpec<unknown>) => {
    specs.push(spec);
    return {};
  }) as Parameters<typeof createFindingsApi>[0];
  return { api: createFindingsApi(request), specs };
}

describe("findings client", () => {
  it("list sends a GET with the query", async () => {
    const { api, specs } = capture();
    await api.list({ severity: ["high", "low"], limit: 500, cursor: undefined });
    expect(specs[0]).toMatchObject({
      method: "GET",
      path: "/api/experimental/findings",
      query: { severity: ["high", "low"], limit: 500 },
    });
  });

  it("get fills the id path parameter", async () => {
    const { api, specs } = capture();
    await api.get("abc/1");
    expect(specs[0]).toMatchObject({ method: "GET", path: "/api/experimental/findings/{id}", params: { id: "abc/1" } });
  });

  it("setStatus posts the body to the status route", async () => {
    const { api, specs } = capture();
    const body = { status: "ignored", reason: "noise", until: "2030-01-01T00:00:00Z" };
    await api.setStatus("f1", body);
    expect(specs[0]).toMatchObject({
      method: "POST",
      path: "/api/experimental/findings/{id}/status",
      params: { id: "f1" },
      body,
    });
  });

  it("source sends context only when given", async () => {
    const { api, specs } = capture();
    await api.source("f1", 8);
    await api.source("f1");
    expect(specs[0]).toMatchObject({
      method: "GET",
      path: "/api/experimental/findings/{id}/source",
      params: { id: "f1" },
      query: { context: 8 },
    });
    expect(specs[1]?.query).toBeUndefined();
  });

  it("source asks for the whole file with full", async () => {
    const { api, specs } = capture();
    await api.source("f1", { full: true });
    await api.source("f1", { context: 3 });
    expect(specs[0]?.query).toEqual({ full: "1" });
    expect(specs[1]?.query).toEqual({ context: 3 });
  });
});
