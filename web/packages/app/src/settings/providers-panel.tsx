import {
  Button,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  providerLogos,
  Skeleton,
  toast,
} from "@bellucode/ui";
import { For, Show, createSignal } from "solid-js";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";
import { afterFailedConnect } from "./connection-form";
import { SettingsGroup } from "./ui";

type Provider = { id: string; name: string; has_credentials: boolean };

/** One provider card; its credential actions (set, remove) live in a dialog. */
function ProviderCard(props: { provider: Provider; api: SettingsApi; compact?: boolean; onChanged: () => void; onConnected?: (id: string) => void }) {
  const [open, setOpen] = createSignal(false);
  const [key, setKey] = createSignal("");
  const [busy, setBusy] = createSignal(false);

  const [failure, setFailure] = createSignal<string | null>(null);

  async function run(action: () => Promise<void>, done: string, connected = false) {
    setBusy(true);
    setFailure(null);
    try {
      await action();
      toast.success(done);
      setKey("");
      setOpen(false);
      props.onChanged();
      if (connected) props.onConnected?.(props.provider.id);
    } catch (error) {
      const failed = afterFailedConnect([{ name: "key", value: key(), secret: true }], describeError(error));
      setKey(failed.fields[0].value);
      setFailure(failed.message);
      toast.error(failed.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div data-provider={props.provider.id} class={cn("flex items-center gap-3 px-4", props.compact ? "min-h-[48px] py-2" : "min-h-[56px] py-2.5")}>
      <ProviderLogo id={props.provider.id} name={props.provider.name} />
      <div class="flex min-w-0 flex-1 flex-col gap-0.5">
        <span class="truncate text-[13px] leading-5 font-medium text-foreground">{props.provider.name}</span>
        <span data-slot="credentials" class="flex items-center gap-1.5 text-[12px] leading-4 text-muted-foreground">
          <span class={cn("size-1.5 rounded-full", props.provider.has_credentials ? "bg-success-foreground" : "bg-fg-faint")} aria-hidden="true" />
          {props.provider.has_credentials ? "Credentials set" : "No credentials"}
        </span>
        <Show when={failure()}>
          {(message) => (
            <span data-slot="failure" role="alert" class="truncate text-[12px] leading-4 text-danger">
              {message()}
            </span>
          )}
        </Show>
      </div>
      <Button type="button" size="sm" variant="outline" onClick={() => setOpen(true)}>
        Manage credentials
      </Button>
      <Dialog open={open()} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{props.provider.name} credentials</DialogTitle>
            <DialogDescription>Set an API key, or remove the stored one.</DialogDescription>
          </DialogHeader>
          <Input
            type="password"
            aria-label={`API key for ${props.provider.name}`}
            value={key()}
            onInput={(event) => setKey(event.currentTarget.value)}
          />
          <DialogFooter>
            <Show when={props.provider.has_credentials}>
              <Button
                type="button"
                variant="destructive"
                disabled={busy()}
                onClick={() => void run(() => props.api.credential.delete(props.provider.id), "Credentials removed")}
              >
                Remove
              </Button>
            </Show>
            <Button
              type="button"
              variant="primary"
              disabled={busy() || !key()}
              onClick={() =>
                void run(() => props.api.credential.set(props.provider.id, { type: "key", key: key() }), "Credentials saved", true)
              }
            >
              Set key
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

/** A provider's mark in a small tile; providers without a mark show their initial. */
function ProviderLogo(props: { id: string; name: string }) {
  const logo = () => providerLogos[props.id];
  return (
    <span
      data-slot="provider-logo"
      aria-hidden="true"
      class="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-hairline bg-background text-foreground"
    >
      <Show
        when={logo()}
        fallback={<span class="text-[13px] leading-none font-semibold uppercase">{(props.name || props.id).charAt(0)}</span>}
      >
        {(l) => (
          <svg viewBox={l().viewBox} width={16} height={16} fill="currentColor">
            <path d={l().d} />
          </svg>
        )}
      </Show>
    </span>
  );
}

export type ProvidersPanelProps = {
  api?: SettingsApi;
  /** Tighter rows, for embedding in onboarding. */
  compact?: boolean;
  /** Called with the provider id after a credential is saved. */
  onConnected?: (providerId: string) => void;
};

/** Provider list with credential management; shared by Settings and onboarding. */
export function ProvidersPanel(props: ProvidersPanelProps) {
  const api = props.api ?? defaultSettingsApi();
  const providers = createLoader(() => api.provider.list());
  return (
    <ScreenError error={providers.error()} onRetry={providers.reload}>
      <Show when={providers.data.loading && !providers.data()}>
        <Skeleton role="status" aria-label="Loading providers" class="h-24 w-full" />
      </Show>
      <SettingsGroup>
        <For each={providers.data()?.data ?? []}>
          {(provider) => (
            <ProviderCard
              provider={provider}
              api={api}
              compact={props.compact}
              onChanged={providers.reload}
              onConnected={props.onConnected}
            />
          )}
        </For>
      </SettingsGroup>
    </ScreenError>
  );
}
