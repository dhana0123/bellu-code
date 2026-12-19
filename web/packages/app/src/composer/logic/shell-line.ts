/**
 * Parses a Composer text as a shell line (Requirement 26.1, 26.6).
 * Returns the command (text after the leading `!`, trimmed) or null when the
 * text is not a shell line or the command is empty.
 */
export function parseShellLine(text: string): string | null {
  const start = text.trimStart();
  if (!start.startsWith("!")) return null;
  const command = start.slice(1).trim();
  return command === "" ? null : command;
}
