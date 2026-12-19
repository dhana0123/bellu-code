export type QueryClass = { kind: "path"; path: string } | { kind: "text"; text: string };

/** A search text is a path when, trimmed, it starts with `/` or `~/` or equals `~`. */
export function classifyQuery(query: string): QueryClass {
  const t = query.trim();
  if (t.startsWith("/") || t.startsWith("~/") || t === "~") return { kind: "path", path: t };
  return { kind: "text", text: t };
}

export function isAbsoluteLike(path: string): boolean {
  return path.startsWith("/") || path.startsWith("~/") || path === "~";
}

/** Cleans an absolute path: collapses repeated slashes and resolves `.` and `..`. */
export function cleanPath(path: string): string {
  const out: string[] = [];
  for (const seg of path.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") out.pop();
    else out.push(seg);
  }
  return "/" + out.join("/");
}

/** Joins a parent folder and a child name with exactly one slash. */
export function joinPath(parent: string, name: string): string {
  const base = parent.replace(/\/+$/, "");
  return `${base}/${name}`;
}

export interface Crumb {
  name: string;
  path: string;
}

/** Breadcrumbs of a path: a root crumb (`/` or `~`) followed by one crumb per segment. */
export function breadcrumbs(path: string): Crumb[] {
  const home = path === "~" || path.startsWith("~/");
  const rootPath = home ? "~" : "/";
  const crumbs: Crumb[] = [{ name: rootPath, path: rootPath }];
  const rest = home ? path.slice(1) : path;
  let acc = home ? "~" : "";
  for (const seg of cleanPath(rest).split("/")) {
    if (seg === "") continue;
    acc += "/" + seg;
    crumbs.push({ name: seg, path: acc });
  }
  return crumbs;
}

function hasControl(s: string): boolean {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c < 0x20 || c === 0x7f) return true;
  }
  return false;
}

/** Returns the reason a folder name is not allowed, or null when it is. */
export function validateFolderName(name: string): string | null {
  const t = name.trim();
  if (t === "") return "Enter a name";
  if (t === "." || t === "..") return "A name cannot be . or ..";
  if (t.includes("/") || t.includes("\\")) return "A name cannot contain / or \\";
  if (hasControl(t)) return "A name cannot contain control characters";
  return null;
}
