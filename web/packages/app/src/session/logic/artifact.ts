import type { Artifact } from "@bellucode/client";

/** How the artifact panel shows an entry file. */
export type PreviewKind = "html" | "svg" | "markdown" | "text" | "image" | "binary";

export function previewKind(entry: string, contentType: string, encoding?: string): PreviewKind {
  const name = entry.toLowerCase();
  if (encoding === "base64") return contentType.startsWith("image/") ? "image" : "binary";
  if (contentType.startsWith("text/html") || name.endsWith(".html") || name.endsWith(".htm")) return "html";
  if (contentType.startsWith("image/svg") || name.endsWith(".svg")) return "svg";
  if (name.endsWith(".md") || name.endsWith(".markdown")) return "markdown";
  return "text";
}

/** "3 files · 12 KB". */
export function artifactSummary(a: Artifact): string {
  const files = a.files ?? [];
  const bytes = files.reduce((n, f) => n + f.size, 0);
  const size = bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${Math.round(bytes / 1024)} KB` : `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  return `${files.length} ${files.length === 1 ? "file" : "files"} · ${size}`;
}

/** Applies an artifact event to a list of one session; null when it does not apply. */
export function applyArtifactEvent(list: readonly Artifact[], sessionId: string, event: { type: string; data: unknown }): Artifact[] | null {
  if (event.type === "artifact.updated") {
    const a = (event.data as { artifact: Artifact }).artifact;
    if (a.session_id !== sessionId) return null;
    return list.some((x) => x.id === a.id) ? list.map((x) => (x.id === a.id ? a : x)) : [...list, a];
  }
  if (event.type === "artifact.deleted") {
    const d = event.data as { artifact_id: string; session_id: string };
    if (d.session_id !== sessionId) return null;
    return list.filter((x) => x.id !== d.artifact_id);
  }
  return null;
}

/** A data: URL for base64 content. */
export function dataUrl(contentType: string, base64: string): string {
  return `data:${contentType.split(";")[0]};base64,${base64}`;
}
