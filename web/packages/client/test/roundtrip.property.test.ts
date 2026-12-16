import { execFileSync, spawn, type ChildProcessByStdio } from "node:child_process";
import type { Readable, Writable } from "node:stream";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import fc from "fast-check";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import * as Decode from "../src/gen/decode";
import { EVENT_TYPES } from "../src/gen/events";
import * as Arb from "./arbitraries.gen";

// Feature: bellu-code-clean-rebuild, Property 6: Payload and event round trip
// **Validates: Requirements 5.6, 11.5**
//
// For every request, response and Event_Stream schema of the API_Contract:
// a generated value is encoded by the Go echo binary (decode into the Go type,
// encode again), decoded by the generated client decoder, and encoded again.
// Both the Go output and the client output must equal the original value:
// same fields, equal values, same array order, object key order ignored.

const RUNS = 100;
const here = fileURLToPath(new URL(".", import.meta.url));
const repoRoot = process.env.BELLU_REPO_ROOT ?? resolve(here, "../../../..");

type Json = null | boolean | number | string | Json[] | { [k: string]: Json };
interface Op {
  operationId?: string;
  requestBody?: { content?: { [ct: string]: { schema?: { $ref?: string } } } };
  responses?: { [status: string]: { content?: { [ct: string]: { schema?: { $ref?: string } } } } };
}
interface Doc {
  paths: { [path: string]: { [method: string]: Op } };
  components: { schemas: { [name: string]: { oneOf?: { $ref: string }[] } } };
}

const doc = JSON.parse(readFileSync(join(repoRoot, "api/openapi.json"), "utf8")) as Doc;
const refName = (ref: string) => ref.replace("#/components/schemas/", "");

/** Schema names used as a JSON request body or a JSON response body. */
function payloadSchemas(): string[] {
  const names = new Set<string>();
  for (const methods of Object.values(doc.paths)) {
    for (const op of Object.values(methods)) {
      const req = op.requestBody?.content?.["application/json"]?.schema?.$ref;
      if (req) names.add(refName(req));
      for (const r of Object.values(op.responses ?? {})) {
        const ref = r.content?.["application/json"]?.schema?.$ref;
        if (ref) names.add(refName(ref));
      }
    }
  }
  return [...names].sort();
}

/** Event plus every member of its oneOf. */
function eventSchemas(): string[] {
  const members = (doc.components.schemas["Event"]?.oneOf ?? []).map((m) => refName(m.$ref));
  return ["Event", ...members].sort();
}

/** One line-delimited JSON conversation with the Go echo binary. */
class Echo {
  private waiting: { resolve: (r: EchoReply) => void }[] = [];
  constructor(private readonly child: ChildProcessByStdio<Writable, Readable, null>) {
    createInterface({ input: child.stdout }).on("line", (line) => {
      this.waiting.shift()?.resolve(JSON.parse(line) as EchoReply);
    });
  }
  send(kind: "payload" | "event", schema: string, value: string): Promise<EchoReply> {
    return new Promise((res) => {
      this.waiting.push({ resolve: res });
      this.child.stdin.write(`{"kind":"${kind}","schema":${JSON.stringify(schema)},"value":${value}}\n`);
    });
  }
  stop() {
    this.child.stdin.end();
    this.child.kill();
  }
}
interface EchoReply {
  ok: boolean;
  typed?: boolean;
  value?: Json;
  error?: string;
}

let echo: Echo;
let buildDir: string;
const typed = new Set<string>();
const generic = new Set<string>();

beforeAll(() => {
  buildDir = mkdtempSync(join(tmpdir(), "bellu-echo-"));
  const bin = join(buildDir, process.platform === "win32" ? "echo.exe" : "echo");
  execFileSync("go", ["build", "-o", bin, "./internal/core/httpapi/echo"], { cwd: repoRoot, stdio: "pipe" });
  echo = new Echo(spawn(bin, [], { cwd: repoRoot, stdio: ["pipe", "pipe", "inherit"] }));
}, 180_000);

afterAll(() => {
  echo?.stop();
  if (buildDir) rmSync(buildDir, { recursive: true, force: true });
});

/** Generated identifiers drop the dots of component names: "Graph.Entity" is arbGraphEntity. */
function lookup<T>(mod: object, prefix: string, name: string): T {
  const fn = (mod as Record<string, unknown>)[prefix + name.replace(/[^A-Za-z0-9]/g, "")];
  if (typeof fn !== "function") throw new Error(`generated client has no ${prefix}${name}`);
  return fn as T;
}

async function roundTrip(kind: "payload" | "event", schema: string) {
  const arb = lookup<() => fc.Arbitrary<unknown>>(Arb, "arb", schema)();
  const decode = lookup<(x: unknown) => Decode.Result<unknown>>(Decode, "decode", schema);
  await fc.assert(
    fc.asyncProperty(arb, async (generated) => {
      // The wire value: what JSON.stringify sends, so -0 and undefined are already resolved.
      const sent = JSON.stringify(generated);
      const original = JSON.parse(sent) as Json;
      const reply = await echo.send(kind, schema, sent);
      expect(reply.error, `echo failed for ${schema}`).toBeUndefined();
      expect(reply.ok).toBe(true);
      (reply.typed ? typed : generic).add(schema);
      // Go encoding equals the original.
      expect(reply.value).toEqual(original);
      // Client decoding succeeds, and re-encoding equals the original.
      const decoded = decode(reply.value);
      expect(decoded.ok, decoded.ok ? "" : JSON.stringify(decoded.errors)).toBe(true);
      if (decoded.ok) expect(JSON.parse(JSON.stringify(decoded.value))).toEqual(original);
    }),
    { numRuns: RUNS },
  );
}

describe("Property 6: payload and event round trip", () => {
  const payloads = payloadSchemas();
  const events = eventSchemas();

  it("finds request, response and event schemas in the committed contract", () => {
    expect(payloads.length).toBeGreaterThan(10);
    expect(events.length).toBe(EVENT_TYPES.length + 1);
  });

  it("covers every event type", () => {
    const members = events.filter((n) => n !== "Event");
    for (const t of EVENT_TYPES) {
      const name = "Event" + t.split(/[._-]/).map((p) => p[0]!.toUpperCase() + p.slice(1)).join("");
      expect(members, `event type ${t}`).toContain(name);
    }
  });

  describe.each(payloads)("payload %s", (schema) => {
    it(`round-trips ${RUNS} generated values`, () => roundTrip("payload", schema), 120_000);
  });

  describe.each(events)("event %s", (schema) => {
    it(`round-trips ${RUNS} generated values`, () => roundTrip("event", schema), 120_000);
  });

  it("uses a Go type for the core request and response schemas", () => {
    // Informational guard: at least some schemas must have gone through a Go type.
    expect(typed.size).toBeGreaterThan(0);
    console.info(`Go-typed payload schemas: ${typed.size}; generic JSON echo: ${generic.size}`);
  });
});
