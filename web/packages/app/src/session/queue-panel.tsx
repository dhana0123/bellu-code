import type { InboxItem } from "@bellucode/client";
import { Button, Input } from "@bellucode/ui";
import { ArrowDown, ArrowLeftRight, ArrowUp, Pencil, X } from "lucide-solid";
import { createSignal, For, Show } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import type { SessionInbox } from "./inbox-strip";
import { deliveryLabel, otherDelivery, previewText } from "./logic/inbox";

const ICON_BUTTON =
  "size-6 shrink-0 p-0 text-icon-muted hover:bg-hover hover:text-foreground";

/**
 * Queue panel: the pending prompts of the session in delivery order, with edit, move up/down,
 * switch between steer and queue, and remove. The list itself is kept current by `createSessionInbox`
 * (`inbox.list` plus `inbox.*` events); this component only issues the actions.
 */
export function QueuePanel(props: { sessionId: string; inbox: SessionInbox }) {
  const client = useClient();
  const [error, setError] = createSignal<string | null>(null);
  const [working, setWorking] = createSignal(false);
  const [editing, setEditing] = createSignal<string | null>(null);
  const [draft, setDraft] = createSignal("");

  const run = async (action: () => Promise<void>) => {
    if (working()) return false;
    setWorking(true);
    try {
      await action();
      setError(null);
      return true;
    } catch (e) {
      setError(describeError(e));
      return false;
    } finally {
      setWorking(false);
    }
  };
  const update = (item: InboxItem, body: Parameters<typeof client.inbox.update>[2]) =>
    run(async () => {
      props.inbox.put(await client.inbox.update(props.sessionId, item.id, body));
      if (body.move) {
        // The server swaps sequence numbers with the neighbour; reload so the order is the server's.
        const list = await client.inbox.list(props.sessionId);
        for (const next of list.data ?? []) props.inbox.put(next);
      }
    });
  const remove = (item: InboxItem) =>
    run(async () => {
      await client.inbox.cancel(props.sessionId, item.id);
      props.inbox.drop(item.id);
      if (editing() === item.id) setEditing(null);
    });

  const canEdit = (item: InboxItem) => item.status === "pending" && item.kind !== "compact";
  const startEdit = (item: InboxItem) => {
    setDraft(item.text ?? "");
    setEditing(item.id);
  };
  const save = async (item: InboxItem) => {
    const text = draft().trim();
    if (!text) {
      setError("The prompt text cannot be empty.");
      return;
    }
    if (text === (item.text ?? "").trim()) {
      setEditing(null);
      return;
    }
    if (await update(item, { text })) setEditing(null);
  };

  return (
    <Show when={props.inbox.items().length > 0}>
      <div data-component="queue-panel" role="region" aria-label="Queued prompts" class="flex flex-col gap-0.5 rounded-lg border border-hairline bg-layer-1 p-1">
        <ol class="flex flex-col gap-0.5">
          <For each={props.inbox.items()}>
            {(item, index) => {
              const preview = () => previewText(item);
              return (
                <li data-inbox-item={item.id} data-delivery={item.delivery} class="flex min-w-0 items-center gap-2 rounded-md px-2 py-0.5">
                  <span data-queue-position class="w-4 shrink-0 text-right text-[11px] leading-4 text-muted-foreground">{index() + 1}</span>
                  <Show
                    when={editing() === item.id}
                    fallback={<span class="min-w-0 flex-1 truncate text-[13px] leading-5 text-foreground">{preview()}</span>}
                  >
                    <Input
                      aria-label={`Edit queued prompt: ${preview()}`}
                      value={draft()}
                      autofocus
                      onInput={(e) => setDraft(e.currentTarget.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          void save(item);
                        } else if (e.key === "Escape") {
                          setEditing(null);
                          setError(null);
                        }
                      }}
                      class="h-7 min-w-0 flex-1 text-[13px]"
                    />
                  </Show>
                  <span
                    data-delivery-chip
                    title={item.delivery === "queue" ? "Starts after the current turn completes" : "Joins the running turn at its next step"}
                    class="inline-flex h-5 shrink-0 items-center rounded-full border border-hairline px-2 text-[11px] leading-4 text-muted-foreground"
                  >
                    {deliveryLabel(item.delivery)}
                  </span>
                  <Show
                    when={editing() === item.id}
                    fallback={
                      <>
                        <Show when={canEdit(item)}>
                          <Button variant="ghost" aria-label={`Edit: ${preview()}`} disabled={working()} onClick={() => startEdit(item)} class={ICON_BUTTON}>
                            <Pencil size={13} />
                          </Button>
                        </Show>
                        <Button variant="ghost" aria-label={`Move up: ${preview()}`} disabled={working() || index() === 0} onClick={() => void update(item, { move: "up" })} class={ICON_BUTTON}>
                          <ArrowUp size={13} />
                        </Button>
                        <Button
                          variant="ghost"
                          aria-label={`Move down: ${preview()}`}
                          disabled={working() || index() === props.inbox.items().length - 1}
                          onClick={() => void update(item, { move: "down" })}
                          class={ICON_BUTTON}
                        >
                          <ArrowDown size={13} />
                        </Button>
                        <Button
                          variant="ghost"
                          aria-label={`${item.delivery === "queue" ? "Switch to steer" : "Switch to queue"}: ${preview()}`}
                          disabled={working()}
                          onClick={() => void update(item, { delivery: otherDelivery(item.delivery) })}
                          class={ICON_BUTTON}
                        >
                          <ArrowLeftRight size={13} />
                        </Button>
                      </>
                    }
                  >
                    <Button variant="secondary" size="sm" disabled={working()} onClick={() => void save(item)} class="h-6 px-2">Save</Button>
                    <Button variant="ghost" size="sm" onClick={() => { setEditing(null); setError(null); }} class="h-6 px-2">Cancel edit</Button>
                  </Show>
                  <Button variant="ghost" aria-label={`Remove: ${preview()}`} disabled={working()} onClick={() => void remove(item)} class={ICON_BUTTON}>
                    <X size={13} />
                  </Button>
                </li>
              );
            }}
          </For>
        </ol>
        <Show when={error()}>
          {(message) => <p role="alert" data-queue-error class="px-2 text-[12px] leading-4 text-danger">{message()}</p>}
        </Show>
      </div>
    </Show>
  );
}
