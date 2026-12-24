import { For, Show } from "solid-js";
import { Collapsible } from "./collapsible";
import { BlockHeaderText, InlineToolRow } from "./inline-row";
import { parseInput } from "./read-renderer";
import type { ToolRendererProps } from "./types";
export type QuestionEntry = { text: string; answers: string[] };
/** Pairs each asked question with its answers from metadata (or the output text when metadata is absent). */
export function parseQuestions(input: string, metadata?: Record<string, unknown>, output = ""): QuestionEntry[] | null {
  const qs = parseInput(input)?.questions;
  if (!Array.isArray(qs) || qs.length === 0) return null;
  const texts: string[] = [];
  for (const q of qs) {
    const t = q && typeof q === "object" ? (q as Record<string, unknown>).text : undefined;
    if (typeof t !== "string" || !t) return null;
    texts.push(t);
  }
  const meta = metadata?.answers;
  let answers: string[][];
  if (Array.isArray(meta)) {
    answers = meta.map((a) => (Array.isArray(a) ? a.filter((s): s is string => typeof s === "string") : []));
  } else {
    answers = texts.map((_, i) => {
      const m = new RegExp(`^${i + 1}\\. .*\\n {3}Answer: (.*)$`, "m").exec(output);
      return m && m[1] !== "Unanswered" ? m[1]!.split(", ") : [];
    });
  }
  return texts.map((text, i) => ({ text, answers: answers[i] ?? [] }));
}
/** Renderer for `question`: the answered block `# Questions` (question muted, answer foreground), else one inline row. */
export function QuestionRenderer(props: ToolRendererProps) {
  const entries = () => parseQuestions(props.view.input, props.view.metadata, props.view.output ?? "");
  const answered = () => props.view.status === "completed";
  return (
    <Show when={answered() && entries()} fallback={<InlineToolRow view={props.view} />}>
      {(list) => (
        <Collapsible
          part="tool"
          status={props.view.status}
          memoryKey={props.part.id}
          open
          header={<BlockHeaderText text="# Questions" status={props.view.status} />}
        >
          <ol class="space-y-2 font-mono text-xs">
            <For each={list()}>
              {(q) => (
                <li data-question-item>
                  <div class="text-muted-foreground" data-question-text>{q.text}</div>
                  <div class="text-foreground" data-question-answer>{q.answers.length ? q.answers.join(", ") : "(no answer)"}</div>
                </li>
              )}
            </For>
          </ol>
        </Collapsible>
      )}
    </Show>
  );
}
