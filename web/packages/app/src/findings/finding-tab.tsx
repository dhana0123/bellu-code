import { createSignal, For, Show } from "solid-js";
import { Button } from "@bellucode/ui";
import { findingLocation, fileHref } from "./file-tab";
import { copyText, fixPrompt } from "./fix-prompt";
import { severityLabel } from "./summary";
import type { Finding } from "./store";

const STATUS_TEXT: Record<string, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
};

/** The finding tab: details, evidence, and the copy actions (fix prompt, finding id). */
export function FindingTab(props: { finding: Finding; onOpenFile?: () => void }) {
  const [copied, setCopied] = createSignal<"" | "prompt" | "id" | "failed">("");
  const copy = async (what: "prompt" | "id") => {
    try {
      await copyText(what === "prompt" ? fixPrompt(props.finding) : props.finding.id);
      setCopied(what);
    } catch {
      setCopied("failed");
    }
  };
  const location = () => findingLocation(props.finding);
  return (
    <div data-slot="dock-finding">
      <header>
        <h2 style={{ margin: "0" }}>{props.finding.title}</h2>
        <span data-badge="severity" data-severity={props.finding.severity}>
          {severityLabel(props.finding.severity)}
        </span>{" "}
        <span data-badge="status" data-status={props.finding.status}>
          {STATUS_TEXT[props.finding.status] ?? props.finding.status}
        </span>
      </header>
      <div data-slot="dock-actions" style={{ display: "flex", gap: "8px" }}>
        <Button onClick={() => void copy("prompt")}>Copy fix prompt</Button>
        <Button onClick={() => void copy("id")}>Copy finding ID</Button>
      </div>
      <p role="status" data-slot="copy-status">
        {copied() === "prompt" ? "Fix prompt copied." : copied() === "id" ? "Finding ID copied." : copied() === "failed" ? "Could not copy." : ""}
      </p>
      <Show when={props.finding.description.trim()}>
        <p data-slot="description">{props.finding.description}</p>
      </Show>
      <dl data-region="facts">
        <dt>Rule</dt>
        <dd>{props.finding.ruleId}</dd>
        <dt>Type</dt>
        <dd>
          {props.finding.type} ({props.finding.category})
        </dd>
        <dt>Project</dt>
        <dd>{props.finding.assetId}</dd>
        <dt>Source</dt>
        <dd>{props.finding.source}</dd>
        <dt>Occurrences</dt>
        <dd>{props.finding.occurrences}</dd>
        <dt>First seen</dt>
        <dd>{props.finding.firstSeen}</dd>
        <dt>Last seen</dt>
        <dd>{props.finding.lastSeen}</dd>
        <Show when={props.finding.riskScore !== undefined}>
          <dt>Risk score</dt>
          <dd>{props.finding.riskScore}</dd>
        </Show>
      </dl>
      <section data-region="evidence" aria-label="Evidence">
        <h3>Evidence ({props.finding.evidence.length})</h3>
        <Show when={props.finding.evidence.length > 0} fallback={<p>No evidence recorded.</p>}>
          <ul style={{ "list-style": "none", margin: "0", padding: "0" }}>
            <For each={props.finding.evidence}>
              {(item) => (
                <li>
                  <span data-cell="kind">{item.kind}</span>{" "}
                  <Show
                    when={item === location() && props.onOpenFile}
                    fallback={<code style={{ "overflow-wrap": "anywhere" }}>{fileHref(item.ref, item.line)}</code>}
                  >
                    <button type="button" data-action="open-file" onClick={() => props.onOpenFile?.()}>
                      {fileHref(item.ref, item.line)}
                    </button>
                  </Show>
                  <Show when={item.excerpt?.trim()}>
                    <pre style={{ overflow: "auto" }}>{item.excerpt}</pre>
                  </Show>
                </li>
              )}
            </For>
          </ul>
        </Show>
      </section>
    </div>
  );
}
