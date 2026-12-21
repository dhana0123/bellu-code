import { describe, expect, test } from "vitest"
import fc from "fast-check"
import { initialOwnGraph, reduce, saveEnabled, testEnabled, type OwnGraphAction, type OwnGraphState } from "./own-graph-logic"

// Feature: onboarding-and-vuln-sources, Property 19: Own_Graph dialog button state
// **Validates: Requirements 9.7, 9.9**

interface Model {
  url: string
  key: string
  testing: boolean
  saving: boolean
  ok: { url: string; key: string } | null
}

const step = (m: Model, a: OwnGraphAction): Model => {
  switch (a.type) {
    case "edit": {
      const url = a.url ?? m.url
      const key = a.key ?? m.key
      const ok = m.ok && m.ok.url === url && m.ok.key === key ? m.ok : null
      return { ...m, url, key, ok }
    }
    case "testStart":
      return { ...m, testing: true }
    case "testDone": {
      if (a.url !== m.url || a.key !== m.key) return { ...m, testing: false }
      return { ...m, testing: false, ok: a.code ? null : { url: a.url, key: a.key } }
    }
    case "saveStart":
      return { ...m, saving: true }
    case "saveDone":
      return { ...m, saving: false }
  }
}

const small = fc.constantFrom("", "a", "b", "https://x")
const code = fc.constantFrom(null, "url_invalid", "unreachable", "timeout", "key_rejected", "incompatible_response" as const)
const action: fc.Arbitrary<OwnGraphAction> = fc.oneof(
  fc.record({ type: fc.constant("edit" as const), url: fc.option(small, { nil: undefined }), key: fc.option(small, { nil: undefined }) }),
  fc.constant({ type: "testStart" as const }),
  fc.record({ type: fc.constant("testDone" as const), url: small, key: small, code }),
  fc.constant({ type: "saveStart" as const }),
  fc.record({ type: fc.constant("saveDone" as const), ok: fc.boolean() }),
) as fc.Arbitrary<OwnGraphAction>

const run = { numRuns: 200 }

describe("Property 19: Own_Graph dialog button state", () => {
  test("matches reference model along any action sequence", () => {
    fc.assert(
      fc.property(fc.array(action, { maxLength: 40 }), (actions) => {
        let s: OwnGraphState = initialOwnGraph()
        let m: Model = { url: "", key: "", testing: false, saving: false, ok: null }
        for (const a of actions) {
          s = reduce(s, a)
          m = step(m, a)
          const busy = m.testing || m.saving
          expect(saveEnabled(s)).toBe(m.ok !== null && m.ok.url === m.url && m.ok.key === m.key && !busy)
          if (busy) expect(testEnabled(s)).toBe(false)
          if (s.testing) expect(testEnabled(s)).toBe(false)
          if (saveEnabled(s)) expect(s.lastOk).toEqual({ url: s.url, key: s.key })
        }
      }),
      run,
    )
  })

  test("a stale testDone never enables Save", () => {
    fc.assert(
      fc.property(fc.array(action, { maxLength: 20 }), small, small, (actions, url, key) => {
        let s = initialOwnGraph()
        for (const a of actions) s = reduce(s, a)
        fc.pre(url !== s.url || key !== s.key)
        const next = reduce(s, { type: "testDone", url, key, code: null })
        expect(next.lastOk).toEqual(s.lastOk)
        expect(next.testing).toBe(false)
        if (!saveEnabled(s)) expect(saveEnabled(next)).toBe(false)
      }),
      run,
    )
  })

  test("a current successful test enables Save when idle; a changing edit disables it", () => {
    fc.assert(
      fc.property(small, small, small, small, (u, k, u2, k2) => {
        fc.pre(u !== "" || k !== "")
        let s = reduce(initialOwnGraph(), { type: "edit", url: u, key: k })
        s = reduce(s, { type: "testStart" })
        expect(saveEnabled(s)).toBe(false)
        expect(testEnabled(s)).toBe(false)
        s = reduce(s, { type: "testDone", url: u, key: k, code: null })
        expect(saveEnabled(s)).toBe(true)
        const edited = reduce(s, { type: "edit", url: u2, key: k2 })
        expect(saveEnabled(edited)).toBe(u2 === u && k2 === k)
        if (u2 !== u || k2 !== k) {
          // stays disabled until a new successful test for the new pair
          expect(saveEnabled(reduce(edited, { type: "testDone", url: u, key: k, code: null }))).toBe(false)
          expect(saveEnabled(reduce(edited, { type: "testDone", url: u2, key: k2, code: null }))).toBe(true)
        }
      }),
      run,
    )
  })
})
