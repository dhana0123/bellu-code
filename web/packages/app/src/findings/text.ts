/** Plain-text helpers for the finding dock: turn ids and timestamps into text a person can read. */

/** "data_exposure" -> "Data exposure". Text without an underscore is returned unchanged. */
export function humanize(value: string): string {
  if (!value.includes("_")) return value;
  const words = value.split("_").filter(Boolean).join(" ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** "data_exposure" and "data_security" -> "Data exposure · Data security"; one empty part is left out. */
export function typeLabel(type: string, category: string): string {
  return [type, category]
    .filter((part) => part.trim() !== "")
    .map(humanize)
    .join(" · ");
}

/** "repository:9615cac8d02f…" -> "repository 9615cac8". Anything else is returned unchanged. */
export function projectLabel(assetId: string): string {
  const m = /^([A-Za-z][\w-]*):([0-9a-f]{12,})$/.exec(assetId);
  return m ? `${m[1]} ${m[2]!.slice(0, 8)}` : assetId;
}

const FORMAT = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

/** "Dec 21, 2026, 5:06 PM" in the reader's locale and time zone; text that is not a date is returned unchanged. */
export function formatWhen(iso: string): string {
  const at = new Date(iso);
  return Number.isNaN(at.getTime()) ? iso : FORMAT.format(at);
}
