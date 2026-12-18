/** Image attachment helpers: decide whether an attachment may be shown inline as an image. */
export interface AttachmentView {
  name: string;
  mime?: string;
  url?: string;
  /** Base64 payload without a `data:` prefix. */
  data?: string;
}

const IMAGE_MIMES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
/** Largest base64 payload (characters) that is rendered inline: 8 MiB. */
export const MAX_BASE64_LENGTH = 8 * 1024 * 1024;
const DATA_URL = /^data:([^;,]+);base64,([A-Za-z0-9+/]*={0,2})$/i;

function sameOrigin(url: string): boolean {
  if (url.startsWith("//") || url.startsWith("\\")) return false;
  try {
    const base = globalThis.location?.origin;
    if (!base || base === "null") return url.startsWith("/");
    return new URL(url, base).origin === base;
  } catch {
    return false;
  }
}

/** The `src` for an inline image, or null when the attachment must render as a plain card. */
export function imageSrc(part: AttachmentView): string | null {
  const mime = (part.mime ?? "").trim().toLowerCase();
  const url = (part.url ?? "").trim();
  if (url.slice(0, 5).toLowerCase() === "data:") {
    const m = DATA_URL.exec(url);
    if (!m || !IMAGE_MIMES.has(m[1]!.toLowerCase()) || m[2]!.length > MAX_BASE64_LENGTH) return null;
    if (mime && mime !== m[1]!.toLowerCase()) return null;
    return url;
  }
  if (!IMAGE_MIMES.has(mime)) return null;
  if (part.data) {
    if (part.data.length > MAX_BASE64_LENGTH || !/^[A-Za-z0-9+/]*={0,2}$/.test(part.data)) return null;
    return `data:${mime};base64,${part.data}`;
  }
  if (url && sameOrigin(url)) return url;
  return null;
}
