// Pure, defensive view of a finding's free-form `details` object.
export type DetailsReference = { kind: "link"; text: string; href: string } | { kind: "text"; text: string };

export type DetailsView = {
  cves: string[];
  cwes: string[];
  references: DetailsReference[];
  remediation: string | undefined;
};

function record(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

function strings(value: unknown): string[] {
  const items = Array.isArray(value) ? value : [value];
  return items
    .filter((item): item is string | number => typeof item === "string" || typeof item === "number")
    .map((item) => String(item).trim())
    .filter((item) => item !== "");
}

function classify(text: string): DetailsReference {
  try {
    const url = new URL(text);
    if (url.protocol === "http:" || url.protocol === "https:") return { kind: "link", text, href: url.href };
  } catch {
    // Not an absolute URL: plain text.
  }
  return { kind: "text", text };
}

function text(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() !== "" ? value : undefined;
}

export function detailsView(details: unknown): DetailsView {
  const d = record(details);
  return {
    cves: strings(d.cve),
    cwes: strings(d.cwe),
    references: strings(d.references).map(classify),
    remediation: text(d.remediation) ?? text(d.fixed_version),
  };
}
