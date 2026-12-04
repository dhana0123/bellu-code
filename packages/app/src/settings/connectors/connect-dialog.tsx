import { Dialog as Kobalte } from "@kobalte/core/dialog"
import type { Connectors } from "@bellucode/schema/connectors"
import { Button } from "@bellucode/ui/button"
import { Dialog, DialogBody, DialogFooter, DialogHeader, DialogTitleGroup } from "@bellucode/ui/dialog"
import { Loader } from "@bellucode/ui/loader"
import { TextField } from "@bellucode/ui/text-field"
import { For, Show } from "solid-js"
import { createStore } from "solid-js/store"
import { useLanguage } from "@/runtime/i18n/language"
import { credentialFields } from "./connection-list"
import { CLIENT_HEADERS, type ConnectorsData } from "./data"
import { failureMessage } from "./errors"
import { clearCredentials } from "./machine"
import type { ConnectTarget } from "./connectors-page"
import { ConnectPage } from "./connect-page"
import "./connectors.css"

/**
 * Connect and Reconnect dialog, mounted by the page while a target is open. The page controls visibility, so this
 * supplies the dialog root the shared `Dialog` content needs, with an overlay, and closes through `props.close`.
 */
export function ConnectDialog(props: { target: ConnectTarget; data: ConnectorsData; close: () => void }) {
  // A new connection is a full page, hosted by the connectors page in place of its content.
  if (!props.target.reconnect)
    return <ConnectPage manifest={props.target.card.manifest} data={props.data} close={props.close} />
  return (
    <Kobalte
      open
      modal
      onOpenChange={(open: boolean) => {
        if (!open) props.close()
      }}
    >
      <Kobalte.Portal>
        <Kobalte.Overlay data-component="dialog-overlay" />
        <ConnectDialogContent {...props} />
      </Kobalte.Portal>
    </Kobalte>
  )
}

function ConnectDialogContent(props: { target: ConnectTarget; data: ConnectorsData; close: () => void }) {
  const language = useLanguage()
  return (
    <Dialog fit class="connectors-dialog">
      <DialogHeader closeLabel={language.t("settings.connectors.action.cancel")}>
        <DialogTitleGroup
          title={
            props.target.reconnect
              ? language.t("settings.connectors.dialog.reconnect.title", { alias: props.target.reconnect.alias })
              : language.t("settings.connectors.dialog.connect.title", { service: props.target.card.manifest.name })
          }
          description={language.t("settings.connectors.dialog.connect.description")}
        />
      </DialogHeader>
      <DialogBody>
        <Show when={props.target.reconnect}>
          {(connection) => <ReconnectForm connection={connection()} data={props.data} close={props.close} />}
        </Show>
      </DialogBody>
    </Dialog>
  )
}

/** Replaces the credential of one Connection. Fields are emptied after success and after failure. */
function ReconnectForm(props: { connection: Connectors.Connection; data: ConnectorsData; close: () => void }) {
  return <TokenReconnectForm {...props} />
}

function TokenReconnectForm(props: { connection: Connectors.Connection; data: ConnectorsData; close: () => void }) {
  const language = useLanguage()
  const reconnect = props.data.createMutation()
  const fields = credentialFields(props.connection)
  const [values, setValues] = createStore<Connectors.CredentialInput>(
    Object.fromEntries(fields.map((field) => [field.name, ""])),
  )
  const ready = () => fields.every((field) => (values[field.name] ?? "").trim() !== "")
  const submit = async (event: SubmitEvent) => {
    event.preventDefault()
    if (!ready() || reconnect.busy() || props.data.offline()) return
    const credential = { ...values }
    const result = await reconnect.run(
      (api, signal) =>
        api.reconnectConnection({ id: props.connection.id, credential }, { signal, headers: CLIENT_HEADERS }),
      () => setValues(clearCredentials(values)),
    )
    if (result) props.close()
  }
  return (
    <form data-component="connection-dialog-form" onSubmit={submit}>
      <TextField label={language.t("settings.connectors.connection.alias")} value={props.connection.alias} readOnly />
      <For each={fields}>
        {(field) => (
          <TextField
            label={language.t(field.label)}
            type="password"
            autocomplete="off"
            spellcheck={false}
            required
            disabled={reconnect.busy() || props.data.offline()}
            value={values[field.name] ?? ""}
            onChange={(value) => {
              setValues({ [field.name]: value })
              reconnect.dismiss()
            }}
          />
        )}
      </For>
      <p data-slot="connection-note">{language.t("settings.connectors.dialog.credential.cleared")}</p>
      <Show when={props.data.offline()}>
        <p role="alert" data-slot="connection-error">
          {language.t("settings.connectors.offline.description")}
        </p>
      </Show>
      <Show when={reconnect.failure()}>
        {(failure) => {
          const message = () => failureMessage(failure())
          return (
            <p role="alert" data-slot="connection-error">
              {language.t("settings.connectors.dialog.reconnect.failed")} {language.t(message().key, message().params)}
            </p>
          )
        }}
      </Show>
      <DialogFooter>
        <Button type="button" variant="neutral" onClick={props.close}>
          {language.t("settings.connectors.action.cancel")}
        </Button>
        <Button type="submit" variant="submit" disabled={!ready() || reconnect.busy() || props.data.offline()}>
          <Show when={reconnect.busy()} fallback={language.t("settings.connectors.action.reconnect")}>
            <Loader class="size-4" aria-hidden="true" />
          </Show>
        </Button>
      </DialogFooter>
    </form>
  )
}
