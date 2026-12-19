/** A skill file cut into its YAML front matter and markdown body. `front + body` is the file. */
export interface SkillDoc {
  /** The `---` front matter including both fences and the line break after it, or "" */
  front: string;
  body: string;
}

const FRONT = /^\uFEFF?---[ \t]*\r?\n[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/;

export function splitFront(text: string): SkillDoc {
  const front = FRONT.exec(text)?.[0] ?? "";
  return { front, body: text.slice(front.length) };
}

/** Joins front matter and body, making sure the front matter ends with a line break. */
export function joinFront(front: string, body: string): string {
  if (front === "") return body;
  return (front.endsWith("\n") ? front : `${front}\n`) + body;
}

/** Rows for a text area showing `text`: its line count, at least 1. */
export const rowsFor = (text: string): number => Math.max(1, text.replace(/\n+$/, "").split("\n").length);
