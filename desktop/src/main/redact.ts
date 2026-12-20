/** Removes secrets from log text before it is written. */

const PATTERNS: RegExp[] = [
  /(authorization\s*[:=]\s*)(?:basic|bearer)?\s*[^\s"',;]+/gi,
  /\bbearer\s+[A-Za-z0-9._~+/=-]{8,}/gi,
  /\bbasic\s+[A-Za-z0-9+/=]{16,}/gi,
  /\bsk-[A-Za-z0-9_-]{16,}/g,
]

const MASK = "[redacted]"

/** `secrets` are exact values to remove, such as the per-launch server password. */
export function redact(text: string, secrets: readonly string[] = []): string {
  let out = text
  for (const s of secrets) {
    if (s.length >= 8) out = out.split(s).join(MASK)
  }
  for (const re of PATTERNS) {
    out = out.replace(re, (_m, prefix?: string) => (typeof prefix === "string" ? `${prefix}${MASK}` : MASK))
  }
  return out
}
