import { findingLocation, fileHref } from "./file-tab";
import type { Finding } from "./store";

/** The first message of the agent session that "Fix now" starts. */
export function fixPrompt(finding: Finding): string {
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

/** Copies text. `navigator.clipboard` needs a secure context, so plain-HTTP origins fall back to a hidden textarea. */
export async function copyText(value: string): Promise<void> {
  if (window.isSecureContext && navigator.clipboard) return navigator.clipboard.writeText(value);
  const area = document.createElement("textarea");
  area.value = value;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.opacity = "0";
  document.body.appendChild(area);
  area.select();
  document.execCommand("copy");
  area.remove();
}
