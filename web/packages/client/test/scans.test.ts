import { describe, expect, it } from "vitest";
import { createScansApi, parseScanStream, RequestError, type ScanStreamMessage } from "../src/index";

function body(chunks: string[]): ReadableStream<Uint8Array> {
  const enc = new TextEncoder();
  return new ReadableStream({
    start(c) {
      for (const x of chunks) c.enqueue(enc.encode(x));
      c.close();
    },
  });
}

async function collect(chunks: string[]): Promise<ScanStreamMessage[]> {
  const out: ScanStreamMessage[] = [];
  for await (const m of parseScanStream(body(chunks))) out.push(m);
  return out;
}

const ev = (seq: number, kind = "file") => JSON.stringify({ seq, ts: "t", kind, file: "a.go" });

describe("scan stream parser", () => {
  it("parses progress, event and done, skipping keepalives", async () => {
    const msgs = await collect([
      `event: progress\ndata: {"percent":40}\n\n`,
      `:keepalive\n\n`,
      `id: 7\nevent: event\ndata: ${ev(7)}\n\n`,
      `event: done\ndata: {"status":"succeeded"}\n\n`,
    ]);
    expect(msgs).toEqual([
      { kind: "progress", percent: 40 },
      { kind: "event", id: "7", event: { seq: 7, ts: "t", kind: "file", file: "a.go" } },
      { kind: "done", status: "succeeded" },
    ]);
  });

  it("handles frames split across chunks and CRLF line ends", async () => {
    const msgs = await collect([`event: prog`, `ress\r\ndata: {"perc`, `ent":5}\r\n\r\n`]);
    expect(msgs).toEqual([{ kind: "progress", percent: 5 }]);
  });

  it("skips malformed JSON, unknown events and wrong shapes", async () => {
    const msgs = await collect([
      `event: progress\ndata: {oops\n\n`,
      `event: other\ndata: {}\n\n`,
      `event: progress\ndata: {"percent":"x"}\n\n`,
      `event: event\ndata: {"seq":1}\n\n`,
      `event: done\ndata: {"status":"failed"}\n\n`,
    ]);
    expect(msgs).toEqual([{ kind: "done", status: "failed" }]);
  });

  it("does not leak an event id into the next frame", async () => {
    const msgs = await collect([
      `id: 3\nevent: event\ndata: ${ev(3)}\n\n`,
      `event: event\ndata: ${ev(4)}\n\n`,
    ]);
    expect(msgs.map((m) => (m.kind === "event" ? m.id : ""))).toEqual(["3", "4"]);
  });

  it("drops an unterminated final frame", async () => {
    expect(await collect([`event: done\ndata: {"status":"ok"}\n`])).toEqual([]);
  });
});

describe("scans api", () => {
  const unused = (() => Promise.reject(new Error("unused"))) as never;

  it("openStream sends Last-Event-ID and the encoded scan id", async () => {
    let seen: { url: string; init: RequestInit } | undefined;
    const fetchFn = (async (url: string, init: RequestInit) => {
      seen = { url, init };
      return new Response(body([`event: done\ndata: {"status":"succeeded"}\n\n`]), { status: 200 });
    }) as unknown as typeof fetch;
    const api = createScansApi(unused, { baseUrl: "http://h/", fetch: fetchFn });
    const out: ScanStreamMessage[] = [];
    for await (const m of api.openStream!("a/b", { lastEventId: "9", signal: new AbortController().signal })) out.push(m);
    expect(out).toEqual([{ kind: "done", status: "succeeded" }]);
    expect(seen?.url).toBe("http://h/api/experimental/scans/a%2Fb/events");
    expect((seen?.init.headers as Record<string, string>)["Last-Event-ID"]).toBe("9");
  });

  it("openStream rejects with RequestError on a non-2xx response", async () => {
    const fetchFn = (async () => new Response("", { status: 404, statusText: "Not Found" })) as unknown as typeof fetch;
    const api = createScansApi(unused, { fetch: fetchFn });
    const it = api.openStream!("x", { signal: new AbortController().signal })[Symbol.asyncIterator]();
    await expect(it.next()).rejects.toMatchObject({ kind: "not_found", status: 404 });
    await expect(it.next()).resolves.toBeDefined();
    expect(RequestError).toBeDefined();
  });

  it("setAutoScan builds the PUT request", async () => {
    let spec: { method: string; path: string; params?: unknown; body?: unknown } | undefined;
    const request = (async (s: typeof spec) => {
      spec = s;
      return { path: "/p", autoScan: false };
    }) as never;
    const root = await createScansApi(request).setAutoScan!("/p", false);
    expect(root.autoScan).toBe(false);
    expect(spec).toMatchObject({
      method: "PUT",
      path: "/api/experimental/scans/projects/{id}/auto-scan",
      params: { id: "/p" },
      body: { autoScan: false },
    });
  });
  it("intel wraps the generated operations", async () => {
    const seen: { operation: string; method: string; path: string }[] = [];
    const replies: Record<string, unknown> = {
      "intel.status": { connected: false, email: "", intelUrl: "u", keyLast4: "", name: "", state: "disconnected" },
      "intel.connect.start": { url: "http://x/authorize" },
      "intel.device.start": { expiresIn: 600, interval: 5, userCode: "AB", verificationUri: "v", verificationUriComplete: "vc" },
      "intel.device.poll": { result: "pending" },
      "intel.disconnect": { upstreamRevoked: true },
    };
    const request = (async (s: { operation: string; method: string; path: string; decode?: (x: unknown) => { ok: boolean; value?: unknown } }) => {
      seen.push({ operation: s.operation, method: s.method, path: s.path });
      const r = s.decode!(replies[s.operation]);
      if (!r.ok) throw new Error("decode");
      return r.value;
    }) as never;
    const intel = createScansApi(request).intel!;
    expect((await intel.status()).state).toBe("disconnected");
    expect((await intel.connect.start()).url).toBe("http://x/authorize");
    expect((await intel.device.start()).userCode).toBe("AB");
    expect((await intel.device.poll()).result).toBe("pending");
    expect((await intel.disconnect()).upstreamRevoked).toBe(true);
    expect(seen.map((x) => `${x.method} ${x.path}`)).toEqual([
      "GET /api/intel/status",
      "POST /api/intel/connect/start",
      "POST /api/intel/device/start",
      "POST /api/intel/device/poll",
      "DELETE /api/intel/connection",
    ]);
  });
  it("intel propagates request errors", async () => {
    const err = new RequestError("conflict", "intel.connect.start", 409, {
      error: { code: "callback_unreachable", message: "m", retryable: false },
    });
    const request = (async () => {
      throw err;
    }) as never;
    await expect(createScansApi(request).intel!.connect.start()).rejects.toBe(err);
  });
});
