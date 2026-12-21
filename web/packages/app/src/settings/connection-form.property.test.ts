import { describe, expect, it } from "vitest";
import fc from "fast-check";
import { afterFailedConnect, failureMessage, type FieldMap, type FormField } from "./connection-form";

// Feature: onboarding-and-vuln-sources, Property 18: Failed provider connection keeps non-secret input
// **Validates: Requirements 4.5**

const runs = { numRuns: 100 };

const fieldArb = fc.record({ name: fc.string(), value: fc.string(), secret: fc.boolean() });
const fieldsArb = fc.array(fieldArb, { maxLength: 12 });
const mapArb = fc.dictionary(
  fc.stringMatching(/^k_[a-z0-9]{1,8}$/),
  fc.record({ value: fc.string(), secret: fc.boolean() }),
  { maxKeys: 12 },
);
const errorArb = fc.oneof(
  fc.string(),
  fc.constant(undefined),
  fc.constant(null),
  fc.anything(),
  fc.string().map((m) => new Error(m)),
  fc.string().map((m) => ({ message: m })),
  fc.string().map((m) => ({ body: { error: { message: m } } })),
);

describe("Property 18: Failed provider connection keeps non-secret input", () => {
  it("array form: non-secret kept, secret emptied, order preserved, input untouched", () => {
    fc.assert(
      fc.property(fieldsArb, errorArb, (fields: FormField[], err) => {
        const snapshot = structuredClone(fields);
        const out = afterFailedConnect(fields, err);
        expect(fields).toEqual(snapshot);
        expect(out.fields).toHaveLength(fields.length);
        out.fields.forEach((f, i) => {
          expect(f.name).toBe(fields[i].name);
          expect(f.secret).toBe(fields[i].secret);
          expect(f.value).toBe(fields[i].secret ? "" : fields[i].value);
        });
        expect(typeof out.message).toBe("string");
        expect(out.message.length).toBeGreaterThan(0);
      }),
      runs,
    );
  });

  it("record form: non-secret kept, secret emptied, keys preserved, input untouched", () => {
    fc.assert(
      fc.property(mapArb, errorArb, (fields: FieldMap, err) => {
        const snapshot = structuredClone(fields);
        const out = afterFailedConnect(fields, err);
        expect(fields).toEqual(snapshot);
        expect(Object.keys(out.fields)).toEqual(Object.keys(fields));
        for (const k of Object.keys(fields)) {
          expect(out.fields[k].secret).toBe(fields[k].secret);
          expect(out.fields[k].value).toBe(fields[k].secret ? "" : fields[k].value);
        }
        expect(out.message.length).toBeGreaterThan(0);
      }),
      runs,
    );
  });

  it("failureMessage always returns a non-empty string", () => {
    fc.assert(
      fc.property(errorArb, (err) => {
        const m = failureMessage(err);
        expect(typeof m).toBe("string");
        expect(m.length).toBeGreaterThan(0);
      }),
      runs,
    );
  });
});
