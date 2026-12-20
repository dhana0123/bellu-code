import fc from "fast-check"
import { describe, expect, it } from "vitest"
import { classifyNavigation, isAllowedPermission, isTrustedSender, isValidPath, parseExternalUrl, parseOpenLink } from "../src/main/policy.ts"

const ORIGIN = "http://127.0.0.1:43210"

describe("parseExternalUrl", () => {
  it("accepts http and https", () => {
    expect(parseExternalUrl("https://example.com/a?b=1")?.hostname).toBe("example.com")
    expect(parseExternalUrl("http://localhost:3000")).not.toBeNull()
  })
  it.each(["file:///etc/passwd", "javascript:alert(1)", "smb://host/share", "data:text/html,hi", "bellu://open?path=/", "/relative", "", "not a url", "  "])(
    "rejects %s",
    (raw) => expect(parseExternalUrl(raw)).toBeNull(),
  )
  it("rejects non-strings and huge input", () => {
    for (const v of [undefined, null, 1, {}, ["https://x"]]) expect(parseExternalUrl(v)).toBeNull()
    expect(parseExternalUrl(`https://x.com/${"a".repeat(5000)}`)).toBeNull()
  })
  it("never accepts a scheme other than http or https (property)", () => {
    fc.assert(
      fc.property(fc.string(), (s) => {
        const u = parseExternalUrl(s)
        return u === null || u.protocol === "http:" || u.protocol === "https:"
      }),
      { numRuns: 500 },
    )
  })
})

describe("classifyNavigation", () => {
  it("keeps same-origin pages in the window", () => {
    expect(classifyNavigation(`${ORIGIN}/session/abc`, ORIGIN)).toBe("allow")
  })
  it("sends other origins to the browser", () => {
    expect(classifyNavigation("https://github.com", ORIGIN)).toBe("external")
    expect(classifyNavigation("http://127.0.0.1:9999/", ORIGIN)).toBe("external")
    expect(classifyNavigation("http://localhost:43210/", ORIGIN)).toBe("external")
  })
  it("drops other schemes", () => {
    expect(classifyNavigation("file:///etc/passwd", ORIGIN)).toBe("deny")
    expect(classifyNavigation("javascript:void(0)", ORIGIN)).toBe("deny")
  })
  it("allows only URLs of the server origin (property)", () => {
    fc.assert(
      fc.property(fc.webUrl({ withQueryParameters: true, withFragments: true }), (url) => {
        const d = classifyNavigation(url, ORIGIN)
        const sameOrigin = new URL(url).origin === ORIGIN
        return sameOrigin ? d === "allow" : d === "external"
      }),
      { numRuns: 300 },
    )
    fc.assert(
      fc.property(fc.webPath(), (path) => classifyNavigation(`${ORIGIN}${path.startsWith("/") ? path : `/${path}`}`, ORIGIN) === "allow"),
      { numRuns: 200 },
    )
  })
})

describe("permissions and senders", () => {
  it("grants only clipboard writes", () => {
    expect(isAllowedPermission("clipboard-sanitized-write")).toBe(true)
    for (const p of ["media", "geolocation", "notifications", "clipboard-read", "openExternal", "fullscreen", "midi"]) {
      expect(isAllowedPermission(p)).toBe(false)
    }
  })
  it("trusts only frames of the server", () => {
    expect(isTrustedSender(`${ORIGIN}/x`, ORIGIN)).toBe(true)
    expect(isTrustedSender("https://evil.example/", ORIGIN)).toBe(false)
    expect(isTrustedSender(undefined, ORIGIN)).toBe(false)
    expect(isTrustedSender("garbage", ORIGIN)).toBe(false)
    expect(isTrustedSender(`${ORIGIN}/x`, "")).toBe(false)
  })
})

describe("paths and deep links", () => {
  it("validates absolute paths", () => {
    expect(isValidPath(process.platform === "win32" ? "C:\\Users" : "/home/user")).toBe(true)
    for (const p of ["", "relative/dir", "./x", "/a\0b", 3, null]) expect(isValidPath(p)).toBe(false)
  })
  it("parses bellu://open?path=", () => {
    const dir = process.platform === "win32" ? "C:\\work" : "/home/me/project"
    expect(parseOpenLink(`bellu://open?path=${encodeURIComponent(dir)}`)).toBe(dir)
    expect(parseOpenLink("bellu://open?path=relative")).toBeNull()
    expect(parseOpenLink("bellu://run?path=/x")).toBeNull()
    expect(parseOpenLink("https://open?path=/x")).toBeNull()
    expect(parseOpenLink("bellu://open")).toBeNull()
  })
})
