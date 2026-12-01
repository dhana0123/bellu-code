import { describe, expect, test } from "bun:test"
import { ClientError } from "@bellucode/client/promise"
import { classifyProjectScanFailure, createProjectOpenScan } from "./project-open-scan"

// Validates: Requirements 33.13, 33.14
const status = (code: number) => new ClientError("UnexpectedStatus", { cause: { status: code }, detail: String(code) })
const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

describe("project open scan", () => {
  test("asks once per directory and never throws", async () => {
    const calls: string[] = []
    const open = createProjectOpenScan({ scan: async (d) => void calls.push(d), log: () => {} })
    open("/a")
    open("/a")
    open("/b")
    open("")
    await settle()
    expect(calls).toEqual(["/a", "/b"])
  })

  test("a synchronous throw is contained and logged", async () => {
    const logged: string[] = []
    const open = createProjectOpenScan({
      scan: () => {
        throw new Error("no sdk")
      },
      log: (m) => void logged.push(m),
    })
    expect(() => open("/a")).not.toThrow()
    await settle()
    expect(logged).toHaveLength(1)
  })

  test("a 404 stops later calls for the server", async () => {
    const calls: string[] = []
    const open = createProjectOpenScan({
      scan: async (d) => {
        calls.push(d)
        throw status(404)
      },
      log: () => {},
    })
    open("/a")
    await settle()
    open("/b")
    await settle()
    expect(calls).toEqual(["/a"])
  })

  test("a full queue lets the directory be asked again; skipped does not", async () => {
    const calls: string[] = []
    const errors = [{ _tag: "ConflictError", code: "queue_full" }, status(200)]
    const open = createProjectOpenScan({
      scan: async (d) => {
        calls.push(d)
        const error = errors.shift()
        if (error) throw error
      },
      log: () => {},
    })
    open("/a")
    await settle()
    open("/a")
    await settle()
    open("/a")
    await settle()
    expect(calls).toEqual(["/a", "/a"])
  })

  test("classifies failures", () => {
    expect(classifyProjectScanFailure(status(200))).toBe("skipped")
    expect(classifyProjectScanFailure(status(404))).toBe("disabled")
    expect(classifyProjectScanFailure({ _tag: "ConflictError", code: "scanner_unavailable" })).toBe("disabled")
    expect(classifyProjectScanFailure(new ClientError("Transport"))).toBe("retry")
    expect(classifyProjectScanFailure(status(500))).toBe("failed")
    expect(classifyProjectScanFailure({ _tag: "InvalidRequestError" })).toBe("failed")
  })
})
