// Attachment classification, size cap and list reducer (Requirements 20.1, 20.8-20.10).
export const ATTACHMENT_CAP = 10 * 1024 * 1024;
export const MAX_ATTACHMENTS = 10;

export type FileLike = { name: string; type: string; size: number };
export type AttachmentKind = "image" | "text" | "binary";

const IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
const TEXT_EXT = new Set([
  "txt", "md", "markdown", "json", "yaml", "yml", "toml", "xml", "csv", "tsv", "log", "ini", "env", "html", "css", "js", "jsx", "ts", "tsx", "mjs", "cjs",
  "go", "py", "rb", "rs", "java", "kt", "c", "h", "cc", "cpp", "hpp", "cs", "php", "sh", "bash", "zsh", "sql", "swift", "lua", "vue", "svelte",
]);
const TEXT_APP = new Set(["application/json", "application/xml", "application/yaml", "application/x-yaml", "application/javascript", "application/typescript", "application/x-sh", "application/toml"]);

export function classifyFile(file: Pick<FileLike, "name" | "type">): AttachmentKind {
  const type = file.type.toLowerCase();
  if (IMAGE_TYPES.has(type)) return "image";
  if (type.startsWith("text/") || TEXT_APP.has(type)) return "text";
  const dot = file.name.lastIndexOf(".");
  if (dot >= 0 && TEXT_EXT.has(file.name.slice(dot + 1).toLowerCase())) return "text";
  return "binary";
}

export function capCheck(file: Pick<FileLike, "name" | "size">): string | null {
  return file.size > ATTACHMENT_CAP ? `${file.name} is larger than 10 MiB and cannot be attached` : null;
}

export type Attachment = { id: string; name: string; kind: AttachmentKind; size: number };
export type AttachmentsState = { list: Attachment[]; error: string | null };
export type AttachmentsAction = { type: "add"; attachment: Attachment } | { type: "remove"; id: string };

export function attachmentsReducer(state: AttachmentsState, action: AttachmentsAction): AttachmentsState {
  if (action.type === "remove") return { list: state.list.filter((a) => a.id !== action.id), error: null };
  const over = capCheck(action.attachment);
  if (over) return { list: state.list, error: over };
  if (state.list.length >= MAX_ATTACHMENTS) return { list: state.list, error: `At most ${MAX_ATTACHMENTS} attachments per message` };
  return { list: [...state.list, action.attachment], error: null };
}
