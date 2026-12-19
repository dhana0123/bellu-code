import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Skeleton,
  toast,
} from "@bellucode/ui";
import { For, Show, createSignal } from "solid-js";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

type Provider = { id: string; name: string; has_credentials: boolean };

/** One provider card; its credential actions (set, remove) live in a dialog. */
function ProviderCard(props: { provider: Provider; api: SettingsApi; onChanged: () => void }) {
  const [open, setOpen] = createSignal(false);
  const [key, setKey] = createSignal("");
  const [busy, setBusy] = createSignal(false);

  async function run(action: () => Promise<void>, done: string) {
    setBusy(true);
    try {
      await action();
      toast.success(done);
      setKey("");
      setOpen(false);
      props.onChanged();
    } catch (error) {
      toast.error(describeError(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card data-provider={props.provider.id}>
      <CardHeader class="flex-row items-center justify-between gap-4">
        <CardTitle>{props.provider.name}</CardTitle>
        <Badge data-slot="credentials" variant={props.provider.has_credentials ? "success" : "secondary"}>
          {props.provider.has_credentials ? "Credentials set" : "No credentials"}
        </Badge>
      </CardHeader>
      <CardContent>
        <Button type="button" onClick={() => setOpen(true)}>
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
                  void run(() => props.api.credential.set(props.provider.id, { type: "key", key: key() }), "Credentials saved")
                }
              >
                Set key
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </CardContent>
    </Card>
  );
}

/** Models and providers: a card per provider with its credential state. */
export function ProvidersPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const providers = createLoader(() => api.provider.list());
  return (
    <section data-page="providers" aria-label="Models and providers" class="flex flex-col gap-4">
      <h2 class="text-[15px] font-semibold text-foreground">Models and providers</h2>
      <ScreenError error={providers.error()} onRetry={providers.reload}>
        <Show when={providers.data.loading && !providers.data()}>
          <Skeleton role="status" aria-label="Loading providers" class="h-24 w-full" />
        </Show>
        <div class="grid gap-4">
          <For each={providers.data()?.data ?? []}>
            {(provider) => <ProviderCard provider={provider} api={api} onChanged={providers.reload} />}
          </For>
        </div>
      </ScreenError>
    </section>
  );
}
