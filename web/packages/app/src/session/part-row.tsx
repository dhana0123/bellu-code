import type { Part } from "@bellucode/client";
import { cn } from "@bellucode/ui";
import { createContext, type JSX, Match, Switch, useContext } from "solid-js";
import { AttachmentView } from "./attachments";
import { MarkdownView } from "./markdown-view";
import { createPacedText } from "./logic/paced-text";
import { describePart, type PartView } from "./parts";
import { Collapsible } from "./tools/collapsible";
import type { ToolView } from "./tools/registry";
import { ThoughtBlock } from "./tools/thought-block";
import { ToolCall } from "./tools/tool-call";

/** Known file paths of the session, used to annotate links in text parts. */
export const LinkTargets = createContext<() => Set<string> | undefined>();

/** Small muted status line of the timeline (synthetic messages, retries, compaction, notices). */
export function Note(props: { kind: string; tone?: "danger"; title?: string; part?: string; children: JSX.Element }) {
  return (
    <p
      role="status"
      data-note={props.kind}
      data-part={props.part}
      title={props.title}
      class={cn("w-full truncate text-[12px] leading-4", props.tone === "danger" ? "text-danger" : "text-fg-faint")}
    >
      {props.children}
    </p>
  );
}

const rec = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

/** A `notice` part (for example "Reasoning was turned off for this turn"): one status line, danger-toned for errors. */
function NoticeLine(props: { part: Part }) {
  const data = () => rec(props.part.data);
  const text = () => (typeof data().text === "string" && data().text ? (data().text as string) : "Notice");
  return (
    <Note kind="notice" part="notice" title={text()} tone={data().level === "error" ? "danger" : undefined}>
      {text()}
    </Note>
  );
}

/** A text part. While streaming, a large backlog is revealed progressively instead of in one jump. */
function TextPart(props: { text: string; targets?: Set<string>; streaming?: boolean }) {
  const paced = createPacedText(
    () => props.text,
    () => props.streaming === true,
  );
  return <MarkdownView text={paced()} targets={props.targets} streaming={props.streaming} />;
}

/** One part as a timeline row body. The Timeline and tool group rows both render parts through this. */
export function PartRow(props: { part: Part; streaming?: boolean }) {
  const targets = useContext(LinkTargets);
  const view = () => describePart(props.part);
  return (
    <Switch>
      <Match when={props.part.type === "notice"}>
        <NoticeLine part={props.part} />
      </Match>
      <Match when={view().kind === "text" && view()}>{(v) => <TextPart text={(v() as Extract<PartView, { kind: "text" }>).text} targets={targets?.()} streaming={props.streaming} />}</Match>
      <Match when={view().kind === "reasoning"}>
        <ThoughtBlock part={props.part} streaming={props.streaming} />
      </Match>
      <Match when={view().kind === "tool" && view()}>{(v) => <ToolCall view={v() as ToolView} part={props.part} />}</Match>
      <Match when={view().kind === "attachment" && view()}>
        {(v) => <AttachmentView attachment={v() as Extract<PartView, { kind: "attachment" }>} />}
      </Match>
      <Match when={view().kind === "compaction" && view()}>
        {(v) => (
          <Collapsible part="compaction" header={<span class="text-xs text-muted-foreground">Conversation compacted</span>}>
            <MarkdownView text={(v() as Extract<PartView, { kind: "compaction" }>).summary} />
          </Collapsible>
        )}
      </Match>
      <Match when={view().kind === "finish" && view()}>
        {(v) => <small data-part="finish" class="text-xs text-muted-foreground">Finished: {(v() as Extract<PartView, { kind: "finish" }>).reason}</small>}
      </Match>
    </Switch>
  );
}
