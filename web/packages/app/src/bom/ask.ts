import type { BomFinding, BomItem, BomTab } from "./store";
import { TAB_LABELS } from "./store";

const MAX_LOCATIONS = 5;
const MAX_VULNS = 5;

/** Prompt that asks Bellu Code about one component of the BOM. */
export function componentPrompt(tab: BomTab, item: BomItem, vulns: readonly BomFinding[]): string {
  const name = item.version ? `${item.name} ${item.version}` : item.name;
  const facts: string[] = [];
  if (item.type) facts.push(`type: ${item.type}`);
  if (item.ecosystem) facts.push(`ecosystem: ${item.ecosystem}`);
  facts.push(`license: ${item.licenses.length > 0 ? item.licenses.join(", ") : "unknown"}`);
  if (item.purl) facts.push(`package URL: ${item.purl}`);
  const lines = [`I am looking at "${name}" in the ${TAB_LABELS[tab]} of this project (${facts.join("; ")}).`];
  if (item.locations.length > 0) {
    const shown = item.locations.slice(0, MAX_LOCATIONS).join(", ");
    const more = item.locations.length > MAX_LOCATIONS ? ` and ${item.locations.length - MAX_LOCATIONS} more` : "";
    lines.push(`It is found in: ${shown}${more}.`);
  }
  if (vulns.length > 0) {
    const shown = vulns.slice(0, MAX_VULNS).map((v) => `${v.rule} (${v.severity})`).join(", ");
    const more = vulns.length > MAX_VULNS ? ` and ${vulns.length - MAX_VULNS} more` : "";
    lines.push(`Known vulnerabilities: ${shown}${more}.`);
  } else {
    lines.push("No vulnerabilities are known for it.");
  }
  lines.push("Explain what it is and why it is in the project, whether I should worry about it, and what I should do (keep, upgrade, replace or remove).");
  return lines.join(" ");
}

/** Prompt that asks Bellu Code to review a whole BOM document. */
export function documentPrompt(tab: BomTab, total: number, findings: number): string {
  const label = TAB_LABELS[tab];
  const count = `${total} component${total === 1 ? "" : "s"}`;
  const vulns = findings > 0 ? ` and ${findings} known vulnerabilit${findings === 1 ? "y" : "ies"}` : "";
  return (
    `Review the ${label} of this project, which lists ${count}${vulns}. ` +
    "Point out the ones that need attention: known vulnerabilities, unknown or restrictive licenses, and components that look outdated or unnecessary. " +
    "Tell me what to deal with first."
  );
}
