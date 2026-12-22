import { mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import fc from "fast-check"
import { afterAll, describe, expect, it } from "vitest"
import { redact } from "../src/main/redact.ts"
import { DEFAULT_SIZE, loadSaved, parseSaved, resolveBounds, writeSaved } from "../src/main/windows/state.ts"
import { releasePage, updateMode, updatesEnabled } from "../src/main/updater-policy.ts"
import { assertBinary, inspectHeader, parseTarget } from "../scripts/check-binary.mts"
import { basicAuthHeader, generatePassword } from "../src/main/server/credentials.ts"

describe("redact", () => {
  it("removes the password, Authorization values and API keys", () => {
    const pw = generatePassword()
    const line = `GET /api/info Authorization: ${basicAuthHeader(pw)} key=sk-abcdefghijklmnopqrstuv pw=${pw}`
    const out = redact(line, [pw])
    expect(out).not.toContain(pw)
    expect(out).not.toContain(basicAuthHeader(pw).slice(6))
    expect(out).not.toContain("sk-abcdefghijklmnopqrstuv")
    expect(out).toContain("/api/info")
  })
  it("never leaks the password, whatever surrounds it (property)", () => {
    fc.assert(
      fc.property(fc.string(), fc.string(), (before, after) => {
        const pw = generatePassword()
        const out = redact(`${before}${pw}${after}`, [pw])
        return !out.includes(pw)
      }),
      { numRuns: 300 },
    )
  })
  it("never leaks an Authorization header value (property)", () => {
    fc.assert(
      fc.property(fc.string(), fc.constantFrom("Basic", "Bearer"), (prefix, scheme) => {
        const token = generatePassword()
        const out = redact(`${prefix} authorization: ${scheme} ${token}`)
        return !out.includes(token)
      }),
      { numRuns: 300 },
    )
  })
})

describe("window state", () => {
  const display = { x: 0, y: 0, width: 1920, height: 1080 }
  it("restores saved bounds when the display is still there", () => {
    const saved = { x: 100, y: 80, width: 1400, height: 900, maximized: true }
    expect(resolveBounds(saved, [display])).toEqual({ bounds: { x: 100, y: 80, width: 1400, height: 900 }, maximized: true })
  })
  it("falls back to the default size when the display is gone", () => {
    const saved = { x: 3000, y: 0, width: 1400, height: 900, maximized: true }
    expect(resolveBounds(saved, [display])).toEqual({ bounds: { ...DEFAULT_SIZE }, maximized: false })
    expect(resolveBounds(null, [display]).bounds).toEqual(DEFAULT_SIZE)
  })
  it("rejects malformed or tiny stored values", () => {
    for (const v of [null, "x", {}, { x: 1, y: 1, width: "a", height: 2 }, { x: 0, y: 0, width: 10, height: 10 }, { x: NaN, y: 0, width: 800, height: 600 }]) {
      expect(parseSaved(v)).toBeNull()
    }
  })
  const dir = mkdtempSync(join(tmpdir(), "bellu-state-"))
  afterAll(() => rmSync(dir, { recursive: true, force: true }))
  it("round-trips through the file and survives a corrupt file", () => {
    const f = join(dir, "sub", "window-state.json")
    writeSaved(f, { x: 1, y: 2, width: 900, height: 700, maximized: false })
    expect(loadSaved(f)).toEqual({ x: 1, y: 2, width: 900, height: 700, maximized: false })
    writeFileSync(f, "{not json")
    expect(loadSaved(f)).toBeNull()
  })
})

describe("updatesEnabled", () => {
  it("runs only in packaged builds with a feed, unless turned off", () => {
    expect(updatesEnabled({}, true, true)).toBe(true)
    expect(updatesEnabled({}, false, true)).toBe(false)
    expect(updatesEnabled({}, true, false)).toBe(false)
    expect(updatesEnabled({ BELLU_DESKTOP_NO_UPDATE: "1" }, true, true)).toBe(false)
  })
})

describe("updateMode", () => {
  it("installs everywhere except on unsigned macOS builds", () => {
    expect(updateMode("win32", undefined)).toBe("auto")
    expect(updateMode("linux", false)).toBe("auto")
    expect(updateMode("darwin", true)).toBe("auto")
    expect(updateMode("darwin", "true")).toBe("auto")
    expect(updateMode("darwin", false)).toBe("notify")
    expect(updateMode("darwin", "false")).toBe("notify")
    expect(updateMode("darwin", undefined)).toBe("notify")
  })
  it("links to the release page of the version", () => {
    expect(releasePage("0.2.0")).toBe("https://github.com/dhana0123/bellu-code/releases/tag/v0.2.0")
    expect(releasePage("v0.2.0-beta.1")).toBe("https://github.com/dhana0123/bellu-code/releases/tag/v0.2.0-beta.1")
  })
})

describe("check-binary", () => {
  function elf(machine: number): Buffer {
    const b = Buffer.alloc(4096)
    b.set([0x7f, 0x45, 0x4c, 0x46], 0)
    b.writeUInt16LE(machine, 18)
    return b
  }
  function macho(cpu: number): Buffer {
    const b = Buffer.alloc(4096)
    b.writeUInt32LE(0xfeedfacf, 0)
    b.writeUInt32LE(cpu, 4)
    return b
  }
  function pe(machine: number): Buffer {
    const b = Buffer.alloc(4096)
    b.set([0x4d, 0x5a], 0)
    b.writeUInt32LE(0x80, 0x3c)
    b.writeUInt32LE(0x00004550, 0x80)
    b.writeUInt16LE(machine, 0x84)
    return b
  }
  it("reads OS and CPU from headers", () => {
    expect(inspectHeader(elf(0x3e))).toEqual({ os: "linux", arch: "x64" })
    expect(inspectHeader(elf(0xb7))).toEqual({ os: "linux", arch: "arm64" })
    expect(inspectHeader(macho(0x0100000c))).toEqual({ os: "darwin", arch: "arm64" })
    expect(inspectHeader(macho(0x01000007))).toEqual({ os: "darwin", arch: "x64" })
    expect(inspectHeader(pe(0x8664))).toEqual({ os: "windows", arch: "x64" })
    expect(inspectHeader(pe(0xaa64))).toEqual({ os: "windows", arch: "arm64" })
    expect(inspectHeader(Buffer.from("#!/bin/sh\necho hi\n".padEnd(100)))).toBeNull()
  })
  const dir = mkdtempSync(join(tmpdir(), "bellu-bin-"))
  afterAll(() => rmSync(dir, { recursive: true, force: true }))
  const big = (head: Buffer) => Buffer.concat([head, Buffer.alloc(2 * 1024 * 1024)])
  it("rejects a missing file, a wrong OS and a wrong CPU", () => {
    expect(() => assertBinary(join(dir, "nope"), { os: "linux", arch: "x64" })).toThrow(/missing/)
    const f = join(dir, "bellu")
    writeFileSync(f, big(pe(0x8664)))
    expect(() => assertBinary(f, { os: "linux", arch: "x64" })).toThrow(/built for windows-x64/)
    writeFileSync(f, big(elf(0xb7)))
    expect(() => assertBinary(f, { os: "linux", arch: "x64" })).toThrow(/built for linux-arm64/)
    writeFileSync(f, big(elf(0x3e)))
    expect(() => assertBinary(f, { os: "linux", arch: "x64" })).not.toThrow()
    writeFileSync(f, elf(0x3e))
    expect(() => assertBinary(f, { os: "linux", arch: "x64" })).toThrow(/too small/)
  })
  it("parses targets", () => {
    expect(parseTarget("windows-x64")).toEqual({ os: "windows", arch: "x64" })
    expect(parseTarget("darwin-arm64")).toEqual({ os: "darwin", arch: "arm64" })
    expect(parseTarget("linux-amd64")).toEqual({ os: "linux", arch: "x64" })
    expect(() => parseTarget("plan9-mips")).toThrow()
  })
})
