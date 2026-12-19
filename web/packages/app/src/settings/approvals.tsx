import type { PermissionRule } from "@bellucode/client";
import { Button, Input, Skeleton } from "@bellucode/ui";
import { createSignal, For, Show } from "solid-js";
import { describeError, ScreenError } from "../shell/errors";
import { createLoader, defaultSettingsApi, type SettingsApi } from "./api";

/** Saved "Allow always" approvals: one row per tool and pattern, with edit and revoke. */
export function ApprovalsPage(props: { api?: SettingsApi }) {
  const api = props.api ?? defaultSettingsApi();
  const rules = createLoader(() => api.permission.rule.list());
  const [editing, setEditing] = createSignal<string | null>(null);
  const [draft, setDraft] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);

  const run = async (fn: () => Promise<unknown>) => {
    if (busy()) return;
    setBusy(true);
    setError(null);
    try {
      await fn();
      setEditing(null);
      rules.reload();
    } catch (e) {
      setError(describeError(e));
    } finally {
      setBusy(false);
    }
  };
  const startEdit = (rule: PermissionRule) => {
    setDraft(rule.pattern);
    setEditing(rule.id);
  };

  return (
    <section data-page="approvals" aria-label="Saved approvals" class="flex flex-col gap-4">
      <div class="flex flex-col gap-1">
        <h2 class="text-[15px] font-semibold text-foreground">Saved approvals</h2>
        <p class="text-[13px] leading-5 text-muted-foreground">
          Calls that match a saved approval run without asking. They are saved per project when you choose "Allow always".
        </p>
      </div>
      <Show when={error()}>{(m) => <p role="alert" data-approvals-error class="text-[13px] text-danger">{m()}</p>}</Show>
      <ScreenError error={rules.error()} onRetry={rules.reload}>
        <Show when={rules.data.loading && !rules.data()}>
          <Skeleton role="status" aria-label="Loading approvals" class="h-16 w-full" />
        </Show>
        <Show when={rules.data() && (rules.data()?.data ?? []).length === 0}>
          <p data-slot="empty" class="text-[13px] text-muted-foreground">No saved approvals yet.</p>
        </Show>
        <ul class="flex flex-col divide-y divide-hairline rounded-lg border border-hairline">
          <For each={rules.data()?.data ?? []}>
            {(rule) => (
              <li data-rule={rule.id} class="flex items-center gap-3 px-3 py-2 text-[13px] leading-5">
                <code class="shrink-0 rounded bg-layer-2 px-1.5 font-mono text-[12px] text-foreground">{rule.tool}</code>
                <Show
                  when={editing() === rule.id}
                  fallback={<span class="min-w-0 flex-1 truncate font-mono text-[12px] text-muted-foreground">{rule.pattern}</span>}
                >
                  <Input
                    aria-label={`Pattern for ${rule.tool}`}
                    value={draft()}
                    onInput={(e) => setDraft(e.currentTarget.value)}
                    class="h-7 min-w-0 flex-1 font-mono text-[12px]"
                  />
                </Show>
                <Show
                  when={editing() === rule.id}
                  fallback={
                    <>
                      <Button variant="ghost" size="sm" disabled={busy()} onClick={() => startEdit(rule)}>
                        Edit
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={busy()}
                        onClick={() => void run(() => api.permission.rule.delete(rule.id))}
                      >
                        Revoke
                      </Button>
                    </>
                  }
                >
                  <Button
                    size="sm"
                    disabled={busy() || !draft().trim()}
                    onClick={() => void run(() => api.permission.rule.update(rule.id, { pattern: draft().trim() }))}
                  >
                    Save
                  </Button>
                  <Button variant="ghost" size="sm" disabled={busy()} onClick={() => setEditing(null)}>
                    Cancel
                  </Button>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </ScreenError>
    </section>
  );
}
