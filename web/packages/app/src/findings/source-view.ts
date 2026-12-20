import type { SourceWindow } from "@bellucode/client";
import { findingLocation } from "./location";
import type { Finding } from "./store";

export interface SourceViewLine {
  number: number;
  text: string;
  highlighted: boolean;
}

/**
 * The lines of a source window with their 1-based numbers. A line is highlighted when it lies in the finding's
 * range: the window's `startLine..endLine`, or the finding's evidence line when the server gave no range.
 */
export function sourceView(window: SourceWindow, finding: Pick<Finding, "evidence">): SourceViewLine[] {
  const evidenceLine = findingLocation(finding)?.line;
  const hasRange = window.startLine >= 1 && window.endLine >= window.startLine;
  const start = hasRange ? window.startLine : (evidenceLine ?? 0);
  const end = hasRange ? window.endLine : (evidenceLine ?? 0);
  return window.lines.map((text, index) => {
    const number = window.firstLine + index;
    return { number, text, highlighted: start >= 1 && number >= start && number <= end };
  });
}

/** The finding's lines in a source window, as a mark for the code view; null when there is no line to mark. */
export function sourceMark(window: SourceWindow, finding: Pick<Finding, "evidence">): { start: number; end: number } | null {
  const marked = sourceView(window, finding).filter((line) => line.highlighted);
  return marked.length > 0 ? { start: marked[0]!.number, end: marked[marked.length - 1]!.number } : null;
}
