import { createSignal, For, Show } from "solid-js";
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, type BadgeVariant } from "@bellucode/ui";
import { findingLocation, fileHref } from "./file-tab";
import { copyText, fixPrompt } from "./fix-prompt";
import { severityLabel } from "./summary";
import type { Finding, Severity } from "./store";
const STATUS_TEXT: Record<string, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
};
const SEVERITY_VARIANT: Record<Severity, BadgeVariant> = {
  critical: "sev-critical",
  high: "sev-high",
  medium: "sev-medium",
  low: "sev-low",
  info: "sev-info",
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
  const facts = () => {
    const f = props.finding;
    const rows: [string, string | number][] = [
      ["Rule", f.ruleId],
      ["Type", `${f.type} (${f.category})`],
      ["Project", f.assetId],
      ["Source", f.source],
      ["Occurrences", f.occurrences],
      ["First seen", f.firstSeen],
      ["Last seen", f.lastSeen],
    ];
    if (f.riskScore !== undefined) rows.push(["Risk score", f.riskScore]);
    return rows;
  };
  return (
    <div data-slot="dock-finding" class="flex flex-col gap-4 p-4">
      <header class="flex flex-col gap-2">
        <h2 class="m-0 text-lg font-semibold">{props.finding.title}</h2>
        <div class="flex gap-2">
          <Badge variant={SEVERITY_VARIANT[props.finding.severity]} data-badge="severity" data-severity={props.finding.severity}>
            {severityLabel(props.finding.severity)}
          </Badge>
          <Badge variant="outline" data-badge="status" data-status={props.finding.status}>
            {STATUS_TEXT[props.finding.status] ?? props.finding.status}
          </Badge>
        </div>
      </header>
      <div data-slot="dock-actions" class="flex gap-2">
        <Button onClick={() => void copy("prompt")}>Copy fix prompt</Button>
        <Button variant="outline" onClick={() => void copy("id")}>
          Copy finding ID
        </Button>
      </div>
      <p role="status" data-slot="copy-status" class="m-0 min-h-5 text-sm text-muted-foreground">
        {copied() === "prompt" ? "Fix prompt copied." : copied() === "id" ? "Finding ID copied." : copied() === "failed" ? "Could not copy." : ""}
      </p>
      <Show when={props.finding.description.trim()}>
        <p data-slot="description" class="m-0 text-sm">
          {props.finding.description}
        </p>
      </Show>
      <Card>
        <CardContent class="p-4">
          <dl data-region="facts" class="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
            <For each={facts()}>
              {([name, value]) => (
                <>
                  <dt class="text-muted-foreground">{name}</dt>
                  <dd class="m-0 break-words">{value}</dd>
                </>
              )}
            </For>
          </dl>
        </CardContent>
      </Card>
      <Card data-region="evidence" aria-label="Evidence">
        <CardHeader>
          <CardTitle class="text-base">Evidence ({props.finding.evidence.length})</CardTitle>
        </CardHeader>
        <CardContent>
          <Show when={props.finding.evidence.length > 0} fallback={<p class="m-0 text-sm text-muted-foreground">No evidence recorded.</p>}>
            <ul class="m-0 flex list-none flex-col gap-3 p-0">
              <For each={props.finding.evidence}>
                {(item) => (
                  <li class="flex flex-col gap-1">
                    <div class="flex items-center gap-2">
                      <Badge variant="outline" data-cell="kind">
                        {item.kind}
                      </Badge>
                      <Show
                        when={item === location() && props.onOpenFile}
                        fallback={<code class="break-all font-mono text-xs">{fileHref(item.ref, item.line)}</code>}
                      >
                        <button
                          type="button"
                          data-action="open-file"
                          class="break-all text-left font-mono text-xs underline"
                          onClick={() => props.onOpenFile?.()}
                        >
                          {fileHref(item.ref, item.line)}
                        </button>
                      </Show>
                    </div>
                    <Show when={item.excerpt?.trim()}>
                      <pre class="m-0 overflow-auto rounded-md bg-muted p-2 font-mono text-xs">{item.excerpt}</pre>
                    </Show>
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </CardContent>
      </Card>
    </div>
  );
}
