import type { Message, Part } from "@bellucode/client";
import { createMemo, For, Match, Show, Switch } from "solid-js";
import "katex/dist/katex.min.css";
import { renderMarkdown } from "./markdown";
import { describePart, type PartView } from "./parts";

function Markdown(props: { text: string }) {
  const html = createMemo(() => renderMarkdown(props.text));
  // Output is sanitised by renderMarkdown (raw HTML escaped, unsafe links dropped).
  return <div data-markdown innerHTML={html()} />;
}

function PartBlock(props: { view: PartView }) {
  return (
    <Switch>
      <Match when={props.view.kind === "text" && props.view}>{(v) => <Markdown text={v().text} />}</Match>
      <Match when={props.view.kind === "reasoning" && props.view}>
        {(v) => (
          <details data-part="reasoning">
            <summary>Reasoning</summary>
            <Markdown text={v().text} />
          </details>
        )}
      </Match>
      <Match when={props.view.kind === "tool" && props.view}>
        {(v) => {
          const t = () => v() as Extract<PartView, { kind: "tool" }>;
          return (
            <details data-part="tool" data-status={t().status} open={t().status === "error"}>
              <summary>
                {t().tool} <small data-tool-status>{t().status}</small>
              </summary>
              <Show when={t().input}>
                <pre data-tool-input>{t().input}</pre>
              </Show>
              <Show when={t().output}>
                <pre data-tool-output>{t().output}</pre>
              </Show>
              <Show when={t().error}>
                <pre data-tool-error role="alert">{t().error}</pre>
              </Show>
            </details>
          );
        }}
      </Match>
      <Match when={props.view.kind === "attachment" && props.view}>
        {(v) => <p data-part="attachment">Attachment: {(v() as Extract<PartView, { kind: "attachment" }>).name}</p>}
      </Match>
      <Match when={props.view.kind === "compaction" && props.view}>
        {(v) => (
          <details data-part="compaction">
            <summary>Conversation compacted</summary>
            <Markdown text={(v() as Extract<PartView, { kind: "compaction" }>).summary} />
          </details>
        )}
      </Match>
      <Match when={props.view.kind === "finish" && props.view}>
        {(v) => <small data-part="finish">Finished: {(v() as Extract<PartView, { kind: "finish" }>).reason}</small>}
      </Match>
    </Switch>
  );
}

/** One session's messages in `seq` order, each with its parts in `ordinal` order. */
export function Timeline(props: { messages: readonly Message[]; parts: Record<string, Part[]> }) {
  return (
    <div data-timeline>
      <For each={props.messages}>
        {(message) => (
          <article data-message-id={message.id} data-role={message.role}>
            <header>
              <strong>{message.role === "user" ? "You" : message.agent || "Assistant"}</strong>
              <Show when={message.outcome && message.outcome !== "completed"}>
                <small data-outcome> {message.outcome}</small>
              </Show>
            </header>
            <For each={props.parts[message.id] ?? []}>{(part) => <PartBlock view={describePart(part)} />}</For>
            <Show when={message.error}>
              <p role="alert" data-message-error>
                This message ended with an error.
              </p>
            </Show>
          </article>
        )}
      </For>
    </div>
  );
}
