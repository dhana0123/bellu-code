import { createEffect, createMemo, createSignal, onCleanup, Show, untrack, type Component, type JSX } from "solid-js"
import { Button } from "@bellucode/ui/button"
import { Select } from "@bellucode/ui/select"
import type { CveMode } from "@bellucode/client"
import { useLanguage } from "@/runtime/i18n/language"
import { useServerSDK } from "@/runtime/server/client"
import { SettingsList } from "@/settings/list"
import { SettingsRow } from "@/settings/row"
import { REQUEST_TIMEOUT_MS } from "@/security-scanners/model"
import {
  cveModeAllowed,
  initialCve,
  selectCveData,
  selectCveRejection,
  selectCveSaving,
  transitionCve,
  type CveEvent,
} from "@/security-scanners/cve-machine"
import { rejection } from "@/security-findings/query"
import "@/settings/settings.css"

const MODES = ["db", "graph", "both"] as const

type KeyAction = { type: "idle" } | { type: "busy"; action: "connect" | "remove" } | { type: "failed"; message: string }

/**
 * Security Graph settings: the CVE data source and the connection to the Bellu Security Knowledge Graph (BSKG).
 * The server requests a per-install API key from BSKG and keeps it in the vault. This page only shows the last four
 * characters of the key, never the key.
 */
export const SettingsSecurityGraph: Component<{ headerAction?: JSX.Element }> = (props) => {
  const language = useLanguage()
  const sdk = useServerSDK()
  const [machine, setMachine] = createSignal(initialCve)
  const [keyAction, setKeyAction] = createSignal<KeyAction>({ type: "idle" })

  const dispatch = (event: CveEvent) => {
    const previous = untrack(machine)
    const next = transitionCve(previous, event)
    if (next !== previous) setMachine(next)
  }
  onCleanup(() => dispatch({ type: "disposed" }))

  const loading = createMemo(() => {
    const current = machine()
    return current.type === "loading" ? current.attempt : undefined
  })
  createEffect(() => {
    const attempt = loading()
    if (attempt === undefined) return
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
    onCleanup(() => {
      clearTimeout(timer)
      controller.abort()
    })
    void sdk.api.experimental.cve.status({ signal: controller.signal }).then(
      (data) => dispatch({ type: "loaded", attempt, data }),
      () => dispatch({ type: "failed", attempt }),
    )
  })

  const saving = createMemo(() => {
    const current = machine()
    return current.type === "ready" && current.save.type === "saving" ? current.attempt : undefined
  })
  createEffect(() => {
    const attempt = saving()
    const mode = untrack(() => selectCveSaving(machine()))
    if (attempt === undefined || !mode) return
    void sdk.api.experimental.cve.setMode({ mode }).then(
      () => dispatch({ type: "saved", attempt }),
      (error: unknown) =>
        dispatch({ type: "rejected", attempt, message: rejection(error).message || language.t("security.cve.error.save") }),
    )
  })

  const run = (action: "connect" | "remove") => {
    if (untrack(keyAction).type === "busy") return
    setKeyAction({ type: "busy", action })
    const call = action === "connect" ? sdk.api.experimental.cve.registerKey() : sdk.api.experimental.cve.removeKey()
    void call.then(
      () => {
        setKeyAction({ type: "idle" })
        dispatch({ type: "refresh" })
      },
      (error: unknown) => {
        const reason = rejection(error)
        const message =
          action === "remove"
            ? language.t("settings.securityGraph.error.remove")
            : reason.field === "url"
              ? language.t("settings.securityGraph.error.noUrl")
              : reason.field === "mode"
                ? language.t("settings.securityGraph.error.flag")
                : language.t("settings.securityGraph.error.connect", { reason: reason.message || "unknown" })
        setKeyAction({ type: "failed", message })
      },
    )
  }

  const data = () => selectCveData(machine())
  const busy = () => {
    const current = keyAction()
    return current.type === "busy" ? current.action : undefined
  }
  const failure = () => {
    const current = keyAction()
    return current.type === "failed" ? current.message : undefined
  }

  const keyText = (key: NonNullable<ReturnType<typeof data>>["bskgKey"]) => {
    if (!key.configured) return language.t("settings.securityGraph.key.none")
    return key.last4
      ? language.t("settings.securityGraph.key.value", { last4: key.last4 })
      : language.t("settings.securityGraph.key.set")
  }
  const storage = (key: NonNullable<ReturnType<typeof data>>["bskgKey"]) =>
    key.configured
      ? language.t(key.persistent ? "settings.securityGraph.key.vault" : "settings.securityGraph.key.memory")
      : language.t("settings.securityGraph.status.noKey")

  return (
    <>
      <div class="settings-tab-header">
        <div class="settings-tab-header-row">
          <div class="flex min-w-0 flex-col gap-1">
            <h2 class="settings-tab-title">{language.t("settings.tab.securityGraph")}</h2>
            <span class="text-11-regular text-v2-text-text-muted">{language.t("settings.securityGraph.description")}</span>
          </div>
          <div class="settings-tab-header-actions">{props.headerAction}</div>
        </div>
      </div>

      <div class="settings-tab-body">
        <Show when={machine().type === "failed"}>
          <div class="settings-section" role="alert" data-action="settings-security-graph-load-error">
            <span class="text-12-regular text-v2-text-text-muted">{language.t("settings.securityGraph.error.load")}</span>
            <Button size="small" variant="neutral" onClick={() => dispatch({ type: "refresh" })}>
              {language.t("security.scanners.retry")}
            </Button>
          </div>
        </Show>
        <Show
          when={data()}
          fallback={<span class="text-12-regular text-v2-text-text-muted">{language.t("security.cve.loading")}</span>}
        >
          {(status) => (
            <div class="settings-section">
              <SettingsList>
                <SettingsRow
                  title={language.t("settings.securityGraph.row.mode.title")}
                  description={language.t("settings.securityGraph.row.mode.description")}
                >
                  <div data-action="settings-security-graph-mode">
                    <Select
                      options={MODES.filter((mode) => cveModeAllowed(mode, status()))}
                      current={status().mode}
                      label={(mode: CveMode) => language.t(`security.cve.mode.${mode}`)}
                      onSelect={(mode) => mode && dispatch({ type: "select", mode })}
                      placement="bottom-end"
                      gutter={6}
                    />
                  </div>
                </SettingsRow>
                <SettingsRow
                  title={language.t("settings.securityGraph.row.server.title")}
                  description={language.t("settings.securityGraph.row.server.description")}
                >
                  <span data-action="settings-security-graph-url" class="text-12-regular">
                    {status().bskgUrl || language.t("settings.securityGraph.server.unset")}
                  </span>
                </SettingsRow>
                <SettingsRow
                  title={language.t("settings.securityGraph.row.status.title")}
                  description={
                    status().lastGap
                      ? language.t("security.cve.gap.value", { kind: status().lastGap!.kind, cause: status().lastGap!.cause })
                      : language.t(
                          status().bskgKey.configured ? "security.cve.gap.none" : "settings.securityGraph.status.noKey",
                        )
                  }
                >
                  <span data-action="settings-security-graph-status" class="text-12-regular">
                    {busy() === "connect"
                      ? language.t("settings.securityGraph.status.connecting")
                      : language.t(
                          status().bskgKey.configured && status().bskgReachable
                            ? "settings.securityGraph.status.connected"
                            : "settings.securityGraph.status.notConnected",
                        )}
                  </span>
                </SettingsRow>
                <SettingsRow
                  title={language.t("settings.securityGraph.row.key.title")}
                  description={`${language.t("settings.securityGraph.row.key.description")} ${storage(status().bskgKey)}`}
                >
                  <div class="flex items-center gap-2">
                    <span data-action="settings-security-graph-key" class="text-12-regular">
                      {keyText(status().bskgKey)}
                    </span>
                    <Button
                      size="small"
                      variant="neutral"
                      data-action="settings-security-graph-connect"
                      disabled={busy() !== undefined || !status().graphEnabled}
                      onClick={() => run("connect")}
                    >
                      {language.t(
                        status().bskgKey.configured
                          ? "settings.securityGraph.action.reconnect"
                          : "settings.securityGraph.action.connect",
                      )}
                    </Button>
                    <Show when={status().bskgKey.configured}>
                      <Button
                        size="small"
                        variant="neutral"
                        data-action="settings-security-graph-remove"
                        disabled={busy() !== undefined}
                        onClick={() => run("remove")}
                      >
                        {language.t("settings.securityGraph.action.remove")}
                      </Button>
                    </Show>
                  </div>
                </SettingsRow>
              </SettingsList>
              <Show when={!status().graphEnabled}>
                <p class="text-12-regular text-v2-text-text-muted">{language.t("security.cve.graphFlag")}</p>
              </Show>
              <Show when={selectCveRejection(machine())}>{(message) => <p role="alert">{message()}</p>}</Show>
              <Show when={failure()}>{(message) => <p role="alert">{message()}</p>}</Show>
            </div>
          )}
        </Show>
      </div>
    </>
  )
}
