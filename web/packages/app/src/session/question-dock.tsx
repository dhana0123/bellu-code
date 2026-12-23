import type { QuestionRequest } from "@bellucode/client";
import { Alert, Button, Checkbox, Radio } from "@bellucode/ui";
import { Globe, MessageCircleQuestion } from "lucide-solid";
import { createEffect, createSignal, For, Index, on, onCleanup, Show, type Accessor } from "solid-js";
import { Dynamic } from "solid-js/web";
import { useClient, useEvents } from "../events/provider";
import { describeError } from "../shell/errors";
import {
  applyQuestionEvent,
  buildAnswers,
  canSend,
  dropQuestion,
  emptyDraft,
  itemsOf,
  MAX_ANSWER,
  pickOption,
  questionsFor,
  questionTitle,
  typeAnswer,
  type ItemDraft,
} from "./logic/question";

/**
 * Pending questions of the current session: loaded from `question.list`, kept current by the
 * `question.*` events and reloaded after a resync or a session change.
 */
export function createSessionQuestions(sessionId: Accessor<string>) {
  const client = useClient();
  const events = useEvents();
  const [items, setItems] = createSignal<readonly QuestionRequest[]>([]);
  const load = async (id: string) => {
    try {
      const list = await client.question.list({ session: id });
      if (id === sessionId()) setItems(questionsFor(list.data ?? [], id));
    } catch {
      // Keep what is shown and wait for events.
    }
  };
  const off = events.listen((event) => {
    if (event.type === "server.resync") void load(sessionId());
    else setItems((cur) => applyQuestionEvent(cur, sessionId(), event));
  });
  onCleanup(off);
  createEffect(
    on(sessionId, (id) => {
      setItems([]);
      void load(id);
    }),
  );
  return { items, drop: (id: string) => setItems((cur) => dropQuestion(cur, id)) };
}

export type SessionQuestions = ReturnType<typeof createSessionQuestions>;

/** Dock above the composer. Shows the oldest pending question, or the web search consent. */
export function QuestionDock(props: { sessionId: string; questions: SessionQuestions }) {
  return (
    <Show when={props.questions.items()[0]} keyed>
      {(request) => (
        <QuestionForm
          sessionId={props.sessionId}
          request={request}
          waiting={props.questions.items().length - 1}
          onSettled={() => props.questions.drop(request.id)}
        />
      )}
    </Show>
  );
}

const FIELD =
  "w-full rounded-md border border-hairline bg-layer-1 px-2 py-1.5 text-[13px] leading-5 text-foreground outline-none placeholder:text-fg-faint focus:border-hairline-strong";

function QuestionForm(props: { sessionId: string; request: QuestionRequest; waiting: number; onSettled: () => void }) {
  const client = useClient();
  const items = () => itemsOf(props.request);
  const [drafts, setDrafts] = createSignal<ItemDraft[]>(items().map(emptyDraft));
  const [sending, setSending] = createSignal(false);
  const [error, setError] = createSignal<string | null>(null);
  const [noting, setNoting] = createSignal(false);
  const [note, setNote] = createSignal("");
  const answers = () => buildAnswers(items(), drafts());
  const edit = (i: number, f: (d: ItemDraft) => ItemDraft) => setDrafts((cur) => cur.map((d, j) => (j === i ? f(d) : d)));

  const run = async (action: () => Promise<void>) => {
    if (sending()) return;
    setSending(true);
    setError(null);
    try {
      await action();
      props.onSettled();
    } catch (e) {
      // The question stays pending so the user can try again.
      setError(describeError(e));
    } finally {
      setSending(false);
    }
  };
  const reply = () => run(() => client.question.reply(props.sessionId, props.request.id, { answers: answers() }));
  const dismiss = (message?: string) => {
    const text = message?.trim();
    return run(() => client.question.dismiss(props.sessionId, props.request.id, text ? { message: text } : {}));
  };
  const websearch = () => props.request.kind === "websearch";

  return (
    <div data-component="question-dock" data-kind={props.request.kind}>
      <Alert role="dialog" aria-label={questionTitle(props.request.kind)} class="flex flex-col gap-3 border-hairline bg-layer-2 text-foreground shadow-float">
        <p data-question-title class="flex items-center gap-2 text-sm font-medium">
          <Show when={websearch()} fallback={<MessageCircleQuestion class="size-4" />}>
            <Globe class="size-4" />
          </Show>
          {questionTitle(props.request.kind)}
        </p>
        <Index each={items()}>
          {(item, i) => {
            const draft = () => drafts()[i] ?? emptyDraft();
            const group = () => `${props.request.id}-${i}`;
            return (
              <fieldset data-question-item={i} class="flex min-w-0 flex-col gap-1.5">
                <Show when={item().header}>
                  <legend class="text-[12px] leading-4 text-muted-foreground">{item().header}</legend>
                </Show>
                <p class="text-[13px] leading-5 text-foreground">{item().text}</p>
                <For each={item().options ?? []}>
                  {(option) => (
                    <label class="flex cursor-pointer items-start gap-2 rounded-md px-2 py-1 hover:bg-hover">
                      <Dynamic
                        component={item().multiple ? Checkbox : Radio}
                        name={group()}
                        value={option.label}
                        checked={draft().selected.includes(option.label)}
                        disabled={sending()}
                        onChange={() => edit(i, (d) => pickOption(d, option.label, item().multiple))}
                        class="mt-0.5"
                      />
                      <span class="flex min-w-0 flex-col">
                        <span class="text-[13px] leading-5 text-foreground">{option.label}</span>
                        <Show when={option.description}>
                          <span class="text-[12px] leading-4 text-muted-foreground">{option.description}</span>
                        </Show>
                      </span>
                    </label>
                  )}
                </For>
                <input
                  type="text"
                  aria-label={`Your answer to ${item().header || item().text}`}
                  placeholder={(item().options ?? []).length > 0 ? "Or type your own answer" : "Type your answer"}
                  maxLength={MAX_ANSWER}
                  value={draft().typed}
                  disabled={sending()}
                  onInput={(e) => edit(i, (d) => typeAnswer(d, e.currentTarget.value, item().multiple))}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && canSend(answers())) void reply();
                  }}
                  class={FIELD}
                />
              </fieldset>
            );
          }}
        </Index>
        <Show when={props.waiting > 0}>
          <p data-question-more class="text-[12px] leading-4 text-muted-foreground">{props.waiting} more waiting</p>
        </Show>
        <Show when={error()}>{(message) => <p role="alert" data-question-error class="text-sm text-danger">{message()}</p>}</Show>
        <Show when={noting()}>
          <div data-question-note class="flex flex-col gap-2">
            <textarea
              aria-label="Message for the agent"
              placeholder="Tell the agent what to do instead (optional)"
              maxLength={MAX_ANSWER}
              rows={2}
              value={note()}
              onInput={(e) => setNote(e.currentTarget.value)}
              class={`${FIELD} resize-none`}
            />
            <div class="flex justify-end gap-2">
              <Button variant="ghost" size="sm" disabled={sending()} onClick={() => setNoting(false)}>Cancel</Button>
              <Button variant="outline" size="sm" disabled={sending()} onClick={() => void dismiss(note())}>Dismiss</Button>
            </div>
          </div>
        </Show>
        <Show when={!noting()}>
          <div data-question-actions class="flex justify-end gap-2">
            <Button variant="ghost" size="sm" disabled={sending()} onClick={() => setNoting(true)}>Dismiss…</Button>
            <Button size="sm" disabled={sending() || !canSend(answers())} onClick={() => void reply()}>Send</Button>
          </div>
        </Show>
      </Alert>
    </div>
  );
}
