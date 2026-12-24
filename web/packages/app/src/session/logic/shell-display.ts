// Pure shell-card display logic, ported from OpenCode's util/collapse-tool-output.ts and
// routes/session/index.tsx (ShellDisplay, stoppedShell). One cell per code point.
// No DOM, Solid or measurement code here; column measurement lives in shell-measure.ts.
import { stripAnsi as stripAnsiSequences } from "./ansi";

export const SHELL_MAX_LINES = 10;
export const SHELL_COLUMNS = 100;
/** OpenCode's cap on kept background output. */
export const SHELL_DISPLAY_LIMIT = 1024 * 1024;

export function stripAnsi(text: string): string {
  return stripAnsiSequences(text);
}

/** 10 * max(20, columns - 8 - (running ? 2 : 0)). */
export function shellCharCap(running: boolean, columns: number = SHELL_COLUMNS): number {
  return SHELL_MAX_LINES * Math.max(20, columns - 8 - (running ? 2 : 0));
}

/** "" without a command; `$ ` prefix is omitted while running; `cd <workdir> && ` unless workdir is "." or empty. */
export function shellCommandLine(
  command: string | undefined,
  workdir: string | undefined,
  running: boolean,
): string {
  if (!command) return "";
  const prefix = workdir && workdir !== "." ? `cd ${workdir} && ` : "";
  return (running ? "" : "$ ") + prefix + command;
}

const len = (s: string) => Array.from(s).length;

export function collapseToolOutput(
  output: string,
  maxLines: number,
  maxChars: number,
): { output: string; overflow: boolean } {
  const lines = output.split("\n");
  if (lines.length <= maxLines && len(output) <= maxChars) return { output, overflow: false };
  const visible = lines.slice(0, maxLines);
  if (lines.length > maxLines && visible.length > 0) visible[visible.length - 1] += "…";
  const preview = visible.join("\n");
  if (len(preview) > maxChars) {
    return {
      output: Array.from(preview).slice(0, Math.max(0, maxChars - 1)).join("") + "…",
      overflow: true,
    };
  }
  return { output: preview, overflow: true };
}

function collapseShellCommand(input: string, maxLines: number, lineWidth: number) {
  const visible: string[] = [];
  let lines = 1;
  let width = 0;
  const overflow = Array.from(input).some((ch) => {
    if (ch === "\n") {
      if (lines >= maxLines) return true;
      visible.push(ch);
      lines++;
      width = 0;
      return false;
    }
    if (width + 1 > lineWidth) {
      if (lines >= maxLines) return true;
      lines++;
      width = 0;
    }
    visible.push(ch);
    width += 1;
    return false;
  });
  if (!overflow) return { output: input, overflow, lines };
  if (width >= lineWidth) {
    const removed = visible.pop();
    if (removed !== undefined && removed !== "\n") width -= 1;
  }
  return { output: visible.join("") + "…", overflow, lines };
}

function collapseTail(output: string, maxLines: number, maxChars: number): string {
  const lines = output.split("\n");
  if (lines.length <= maxLines && len(output) <= maxChars) return output;
  const count = Math.max(1, lines.length - Math.max(0, maxLines - 1));
  const label = `(${count} earlier ${count === 1 ? "line" : "lines"})`;
  if (maxLines <= 1) return label;
  const preview = Array.from(lines.slice(-(maxLines - 1)).join("\n"));
  const available = maxChars - len(label) - 1;
  if (available <= 0) return label;
  const tail = preview.slice(-available).join("");
  return tail ? `${label}\n${tail}` : label;
}

export function collapseShellOutput(
  input: string,
  output: string,
  maxLines: number,
  maxChars: number,
): { input: string; output: string; overflow: boolean } {
  if (!input) {
    const collapsed = collapseToolOutput(output, maxLines, maxChars);
    return {
      input,
      output: collapsed.overflow ? collapseTail(output, maxLines, maxChars) : output,
      overflow: collapsed.overflow,
    };
  }
  const commandLines = Math.min(2, maxLines);
  const lineChars = Math.max(1, Math.floor(maxChars / Math.max(1, maxLines)));
  const command = collapseShellCommand(input, commandLines, lineChars);
  if (!output) return { input: command.output, output, overflow: command.overflow };
  const lines = Math.max(1, maxLines - command.lines - 1);
  const chars = Math.max(1, maxChars - len(command.output) - 2);
  const collapsed = collapseToolOutput(output, lines, chars);
  return {
    input: command.output,
    output: collapsed.overflow ? collapseTail(output, lines, chars) : output,
    overflow: command.overflow || collapsed.overflow,
  };
}

/** Split an interrupted shell error into its output and the trailing notice. */
export function stoppedShell(
  status: string,
  error: string | undefined,
  metadata: Record<string, unknown>,
): { output: string; notice: string } | undefined {
  if (status !== "error" || metadata.interrupted !== true) return undefined;
  const notice = metadata.notice;
  if (typeof notice !== "string" || !notice || typeof error !== "string" || !error.endsWith(notice)) {
    return undefined;
  }
  return { output: error.slice(0, -notice.length).replace(/\n+$/, ""), notice };
}

/** Text shown under the command: empty while streaming and for an unexpanded background shell. */
export function shellOutput(args: {
  status: string;
  output?: string;
  background: boolean;
  expanded: boolean;
}): string {
  if (args.status === "streaming") return "";
  if (args.background && !args.expanded) return "";
  const text = args.output ?? "";
  const capped =
    text.length > SHELL_DISPLAY_LIMIT ? text.slice(text.length - SHELL_DISPLAY_LIMIT) : text;
  return stripAnsi(capped.trim());
}
