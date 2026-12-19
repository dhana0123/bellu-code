/** One `key: value` line of a skill's front matter. */
export interface Property {
  key: string;
  value: string;
}

const LINE = /^([A-Za-z0-9_][A-Za-z0-9_./-]*)[ \t]*:[ \t]?(.*)$/;

/** Reads a scalar the way YAML writes simple values: plain, 'single' or "double" quoted. */
function unquote(raw: string): string | null {
  const v = raw.trim();
  if (v.startsWith('"')) {
    try {
      const s: unknown = JSON.parse(v);
      return typeof s === "string" ? s : null;
    } catch {
      return null;
    }
  }
  if (v.startsWith("'")) return v.length >= 2 && v.endsWith("'") ? v.slice(1, -1).replace(/''/g, "'") : null;
  // Block scalars, lists, maps and anchors are not simple values.
  if (/^[|>[{&*!]/.test(v)) return null;
  return v.replace(/[ \t]+#.*$/, "");
}

/**
 * The properties of a front matter block (`---` fences included), or null when it holds anything
 * other than one `key: value` per line (nested maps, lists, multi-line values, comments): such
 * front matter is edited as text instead.
 */
export function parseProperties(front: string): Property[] | null {
  const lines = front.replace(/\r\n/g, "\n").replace(/\n$/, "").split("\n");
  if (lines.length < 2 || lines[0]!.trim() !== "---" || lines.at(-1)!.trim() !== "---") return null;
  const out: Property[] = [];
  for (const line of lines.slice(1, -1)) {
    if (line.trim() === "") continue;
    const m = LINE.exec(line);
    if (!m) return null;
    const value = unquote(m[2]!);
    if (value === null) return null;
    out.push({ key: m[1]!, value });
  }
  return out;
}

/** A value as YAML: plain when that reads back the same, otherwise double-quoted. */
export function yamlValue(value: string): string {
  const plain =
    value !== "" &&
    value === value.trim() &&
    !/^[-?:,[\]{}#&*!|>'"%@`]/.test(value) &&
    !/: |\s#|[\n\t]/.test(value) &&
    !value.endsWith(":") &&
    !/^(true|false|yes|no|on|off|null|~|[-+]?(\d[\d_]*)?\.?\d+([eE][-+]?\d+)?)$/i.test(value);
  return plain ? value : JSON.stringify(value);
}

/** Front matter text for the properties; rows without a key are left out. */
export function serializeProperties(props: readonly Property[]): string {
  const lines = props.filter((p) => p.key.trim() !== "").map((p) => `${p.key.trim()}: ${yamlValue(p.value)}`);
  return `---\n${lines.join("\n")}${lines.length ? "\n" : ""}---\n`;
}
