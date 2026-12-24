// Pure inline-row labels and block headers, ported from OpenCode's util/tool-display.ts and
// routes/session/index.tsx. No colors here; renderers map roles to theme tokens.

type Rec = Record<string, unknown>;
type Fmt = (path: string | undefined) => string;

const str = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);
const num = (v: unknown): number | undefined =>
  typeof v === "number" && Number.isFinite(v) ? v : undefined;

export function canonicalToolName(name: string): string {
  if (name === "bash") return "shell";
  if (name === "task") return "subagent";
  if (name === "apply_patch") return "patch";
  return name;
}

const DISPLAYED = new Set([
  "shell",
  "glob",
  "read",
  "grep",
  "webfetch",
  "websearch",
  "write",
  "edit",
  "subagent",
  "patch",
  "todowrite",
  "question",
  "skill",
]);

export function toolDisplay(name: string): string {
  const canonical = canonicalToolName(name);
  return DISPLAYED.has(canonical) ? canonical : "generic";
}

/** "[k=v, k2=v2]" over string, number and boolean fields; "" when none. */
export function primitiveInputSummary(input: Rec): string {
  const entries = Object.entries(input).filter(
    ([, v]) => typeof v === "string" || typeof v === "number" || typeof v === "boolean",
  );
  if (entries.length === 0) return "";
  return `[${entries.map(([k, v]) => `${k}=${String(v)}`).join(", ")}]`;
}

const DENIED_MARKERS = ["QuestionRejectedError", "rejected permission", "specified a rule", "user dismissed"];

export function isDenied(error: string | undefined): boolean {
  if (!error) return false;
  return DENIED_MARKERS.some((m) => error.includes(m));
}

export function webSearchProviderName(provider: unknown): string {
  const id = str(provider);
  if (!id) return "";
  if (id === "opencode") return "OpenCode";
  return id.charAt(0).toUpperCase() + id.slice(1);
}

export function formatTodoMarker(status: string): string {
  if (status === "completed") return "[✓]";
  if (status === "in_progress") return "[•]";
  if (status === "cancelled") return "[-]";
  return "[ ]";
}

const titlecase = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function matchSuffix(input: Rec, count: number | undefined, fmt: Fmt): string {
  const path = str(input.path);
  let out = path ? ` in ${fmt(path)}` : "";
  if (count !== undefined) out += ` (${count} ${count === 1 ? "match" : "matches"})`;
  return out;
}

function money(cost: number): string {
  return `$${cost.toFixed(2)}`;
}

export function inlineToolLabel(
  tool: string,
  input: Rec,
  metadata: Rec,
  fmt: Fmt,
): { icon: string; label: string; pending: string } {
  const name = canonicalToolName(tool);
  switch (toolDisplay(name)) {
    case "read": {
      let label = `Read ${fmt(str(input.filePath) ?? str(input.path))}`;
      const offset = num(input.offset);
      const limit = num(input.limit);
      if (offset !== undefined || limit !== undefined) {
        const start = offset || 1;
        label += `:${start}-${limit ? start + limit - 1 : ""}`;
      }
      return { icon: "→", label, pending: "Reading file…" };
    }
    case "glob":
      return {
        icon: "✱",
        label: `Glob "${str(input.pattern) ?? ""}"${matchSuffix(input, num(metadata.count), fmt)}`,
        pending: "Finding files…",
      };
    case "grep":
      return {
        icon: "✱",
        label: `Grep "${str(input.pattern) ?? ""}"${matchSuffix(input, num(metadata.matches), fmt)}`,
        pending: "Searching content…",
      };
    case "webfetch":
      return { icon: "%", label: `WebFetch ${str(input.url) ?? ""}`, pending: "Fetching from the web…" };
    case "websearch": {
      const provider = webSearchProviderName(metadata.provider);
      const query = str(input.query) ?? "";
      return {
        icon: "◈",
        label: provider ? `Web Search via ${provider} "${query}"` : `Web Search "${query}"`,
        pending: "Searching web…",
      };
    }
    case "write":
      return {
        icon: "←",
        label: `Write ${fmt(str(input.filePath) ?? str(input.path))}`,
        pending: "Preparing write…",
      };
    case "todowrite":
      return { icon: "⚙", label: "Cleared todos", pending: "Updating todos…" };
    case "question": {
      const n = Array.isArray(input.questions) ? input.questions.length : 0;
      return { icon: "→", label: `Asked ${n} ${n === 1 ? "question" : "questions"}`, pending: "Asking questions…" };
    }
    case "skill":
      return {
        icon: "→",
        label: `Skill "${str(metadata.name) ?? str(input.id) ?? str(input.name) ?? ""}"`,
        pending: "Loading skill…",
      };
    case "subagent": {
      const continuation = Boolean(str(input.sessionID));
      const agent = titlecase(str(input.agent) ?? str(input.subagent_type) ?? "General");
      const description = str(input.description) ?? "Subagent";
      const model = str(metadata.model) ?? str(input.model);
      const cost = num(metadata.cost);
      let label = `${continuation ? "Continue subagent" : `${agent} Subagent`} — ${description}`;
      if (model) label += ` · ${model}`;
      if (cost !== undefined && cost > 0) label += ` · ${money(cost)}`;
      const completed = metadata.status === "completed";
      const icon = metadata.status === "running" ? "│" : continuation ? "↳" : completed ? "✓" : "│";
      return { icon, label, pending: "Delegating…" };
    }
    default: {
      const args = primitiveInputSummary(input).replace(/\s+/g, " ");
      return { icon: "✓", label: `${name}${args ? ` ${args}` : ""}`, pending: name };
    }
  }
}

/** Header of a patch file block. */
export function patchFileHeader(type: string | undefined, path: string, fmt: Fmt = (p) => p ?? ""): string {
  const p = fmt(path);
  if (type === "add") return `# Created ${p}`;
  if (type === "delete") return `# Deleted ${p}`;
  return `← Patched ${p}`;
}

/** Block header for write, edit, patch (without files), question and todo blocks. */
export function blockHeader(
  tool: string,
  input: Rec,
  metadata: Rec,
  status: string,
  fmt: Fmt,
): string | undefined {
  const path = str(input.filePath) ?? str(input.path);
  switch (toolDisplay(tool)) {
    case "write":
      return status === "completed" ? `# Wrote ${fmt(path)}` : undefined;
    case "edit":
      return path ? `← Edit ${fmt(path)}` : "# Preparing edit…";
    case "patch": {
      const files = Array.isArray(metadata.files) ? metadata.files : [];
      if (files.length > 0) return undefined;
      if (status === "error") return "# Patch failed";
      return path ? `Patching ${fmt(path)}` : "Patching";
    }
    case "question": {
      const answers = Array.isArray(metadata.answers) ? metadata.answers : [];
      return answers.length > 0 ? "# Questions" : undefined;
    }
    case "todowrite": {
      const todos = Array.isArray(input.todos) ? input.todos : Array.isArray(metadata.todos) ? metadata.todos : [];
      return status === "completed" && todos.length > 0 ? "# Todos" : undefined;
    }
    default:
      return undefined;
  }
}
