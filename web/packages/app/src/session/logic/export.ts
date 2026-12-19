/** Longest title slug kept in an export filename. */
export const EXPORT_SLUG_MAX = 60;
/** Slug used when the title has no usable characters. */
export const EXPORT_SLUG_FALLBACK = "session";

/** Lowercase ASCII letters, digits and single hyphens; trimmed and length-capped. */
export function slugifyTitle(title: string): string {
  const slug = title
    .normalize("NFKD")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, EXPORT_SLUG_MAX)
    .replace(/-+$/g, "");
  return slug || EXPORT_SLUG_FALLBACK;
}

/** `<title-slug>-<id>.json`, a pure function of title and id. */
export function exportFilename(title: string | undefined, id: string): string {
  return `${slugifyTitle(title ?? "")}-${id}.json`;
}
