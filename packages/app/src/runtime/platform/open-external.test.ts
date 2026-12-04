import { afterEach, describe, expect, mock, test } from "bun:test"

const toasts: unknown[] = []
mock.module("@/shell/notifications/toast", () => ({ showToast: (options: unknown) => toasts.push(options) }))
mock.module("@/runtime/i18n/language", () => ({ useLanguage: () => ({ t: (key: string) => key }) }))

const { openExternalLink } = await import("./open-external")

afterEach(() => {
  toasts.length = 0
})

describe("openExternalLink", () => {
  test("calls platform.openExternal and shows no toast on success", async () => {
    const calls: string[] = []
    openExternalLink({ openExternal: (url) => void calls.push(url) }, "https://a.test", "failed")
    await Promise.resolve()
    expect(calls).toEqual(["https://a.test"])
    expect(toasts).toEqual([])
  })

  test("shows an error toast on rejection", async () => {
    openExternalLink({ openExternal: () => Promise.reject(new Error("no")) }, "https://a.test", "failed")
    await new Promise((resolve) => setTimeout(resolve))
    expect(toasts).toEqual([{ variant: "error", title: "failed" }])
  })

  test("shows an error toast on synchronous throw", () => {
    openExternalLink(
      {
        openExternal: () => {
          throw new Error("no")
        },
      },
      "https://a.test",
      "failed",
    )
    expect(toasts).toEqual([{ variant: "error", title: "failed" }])
  })
})
