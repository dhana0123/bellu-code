import { showToast } from "@/shell/notifications/toast"
import { useLanguage } from "@/runtime/i18n/language"
import type { Platform } from "./platform"

/**
 * Open an external link through `platform.openExternal`. A rejection or throw keeps the current view
 * and shows an error toast; the app window is never navigated as a fallback.
 */
export function openExternalLink(platform: Pick<Platform, "openExternal">, url: string, message: string) {
  const fail = () => showToast({ variant: "error", title: message })
  try {
    void Promise.resolve(platform.openExternal(url)).catch(fail)
  } catch {
    fail()
  }
}

export function useOpenExternal(platform: Pick<Platform, "openExternal">) {
  const language = useLanguage()
  return (url: string) => openExternalLink(platform, url, language.t("common.openLinkFailed"))
}
