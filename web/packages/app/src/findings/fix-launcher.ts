import type { ScanRoot } from "@bellucode/client";
import { localSelection, type Selection } from "../projects/logic/selection";
import type { StartResult } from "../projects/start";
import { describeError } from "../shell/errors";
import type { ProjectEntry } from "../shell/logic/projects";
import { detailsView } from "./details";
import { fileHref, findingLocation } from "./location";
import type { Finding } from "./store";

const trimPath = (path: string) => (path.length > 1 ? path.replace(/[\\/]+$/, "") : path);

/**
 * The workspace project a finding belongs to: the project whose root is the path of the scan root that carries the
 * finding's asset id. Undefined when no scan root or no project matches.
 */
export function resolveProject<P extends Pick<ProjectEntry, "root">>(
  finding: Pick<Finding, "assetId">,
  roots: readonly Pick<ScanRoot, "path" | "assetId">[],
  projects: readonly P[],
): P | undefined {
  if (!finding.assetId) return undefined;
  for (const root of roots) {
    if (root.assetId !== finding.assetId) continue;
    const path = trimPath(root.path);
    const project = projects.find((item) => trimPath(item.root) === path);
    if (project) return project;
  }
  return undefined;
}

/**
 * The first message of the agent session that "Fix" starts. `details` is the free-form details object of the full
 * finding record; its remediation text is added when present.
 */
export function fixPrompt(finding: Finding, details?: unknown): string {
  const location = findingLocation(finding);
  const lines = [
    "Fix this security finding in this project.",
    "",
    `Finding: ${finding.title}`,
    `Severity: ${finding.severity}`,
    `Rule: ${finding.ruleId}`,
    `Type: ${finding.type} (${finding.category})`,
  ];
  if (location) lines.push(`Location: ${fileHref(location.ref, location.line)}`);
  if (finding.description.trim()) lines.push("", "Description:", finding.description.trim());
  const remediation = detailsView(details).remediation?.trim();
  if (remediation) lines.push("", "Remediation:", remediation);
  if (finding.evidence.length > 0) {
    lines.push("", "Evidence:");
    for (const item of finding.evidence) {
      lines.push(`- ${item.kind}: ${fileHref(item.ref, item.line)}`);
      const excerpt = item.excerpt?.trim();
      if (excerpt) lines.push("  ```", ...excerpt.split("\n").map((line) => `  ${line}`), "  ```");
    }
  }
  lines.push(
    "",
    "Read the code at the location and confirm the issue. Make the smallest change that removes the vulnerability " +
      "without changing intended behavior, then explain what you changed. If it is a false positive, say why and " +
      "change nothing.",
  );
  return lines.join("\n");
}

/** Everything `launchFix` needs from the app; each part is replaceable so tests need no server. */
export interface FixEnv {
  /** Creates the session and runs `send` with its id (the shell's `startSession`, bound to its client and scan hook). */
  start(selection: Selection, send: (sessionId: string) => Promise<void>): Promise<StartResult>;
  /** Sends the first message of the session (`session.prompt`). */
  prompt(sessionId: string, text: string): Promise<void>;
  navigate(path: string): void;
  projects(): readonly Pick<ProjectEntry, "key" | "root">[];
  roots(): Promise<readonly Pick<ScanRoot, "path" | "assetId">[]>;
  notify: { error(message: string): void; info(message: string): void };
}
/** Hint shown with the action for findings that were set aside. */
export const REOPEN_HINT = "Reopen the finding to fix it";
/** True for statuses where the Fix action is shown as secondary. */
export const isSetAside = (status: string) => status === "ignored" || status === "accepted_risk";
/**
 * Starts an agent session that fixes the finding. Returns true when the session was created.
 * - session created and prompt sent: navigate to the session.
 * - prompt not sent: navigate anyway and show an error toast (the prompt can be copied from the finding tab).
 * - session not created: stay on the page and show an error toast.
 * - no matching project: create the session without a project and say so in a toast.
 */
export async function launchFix(env: FixEnv, finding: Finding, details?: unknown): Promise<boolean> {
  let roots: Awaited<ReturnType<FixEnv["roots"]>> = [];
  try {
    roots = await env.roots();
  } catch {
    roots = [];
  }
  const project = resolveProject(finding, roots, env.projects());
  if (!project) {
    env.notify.info(`No project matches "${finding.assetId || "this finding"}". Starting the session without a project.`);
  }
  const text = fixPrompt(finding, details);
  try {
    const { session, error } = await env.start(localSelection(project?.key ?? ""), (id) => env.prompt(id, text));
    if (error !== undefined) {
      env.notify.error(`The session was created but the fix prompt was not sent: ${describeError(error)} Use "Copy fix prompt" to send it yourself.`);
    }
    env.navigate(`/session/${session.id}`);
    return true;
  } catch (error) {
    env.notify.error(`Could not start a session: ${describeError(error)}`);
    return false;
  }
}
