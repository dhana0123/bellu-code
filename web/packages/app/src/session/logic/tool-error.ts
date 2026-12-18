export type ToolErrorInput = { tool: string; error?: string; output?: string; metadata?: Record<string, unknown> };
export type ToolErrorInfo = { title: string; message: string; hint?: string };
const TIMEOUT_HINT = "Rerun with a larger timeout";
const EDIT_HINT = "Read the file again, then retry with more surrounding text";
const FETCH_HINT = "Retry later or change the query";
/** True when the failure text says the user (or an abort) rejected the call. */
const isRejected = (text: string) => /\brejected\b|\bdeclined\b|\bdenied\b/i.test(text);
const isTimeoutText = (text: string) => /timed out/i.test(text);
const isEditMiss = (text: string) => /could not find oldstring|found \d+ matches for oldstring|not found/i.test(text) && !/^file not found/i.test(text.trim());
/** Maps a failed tool call to the title, message and optional retry hint of the error card (Requirement 7). */
export function describeToolError(input: ToolErrorInput): ToolErrorInfo {
  const message = (input.error || input.output || "").trim();
  const meta = input.metadata ?? {};
  if (isRejected(message)) return { title: "Rejected", message };
  const timedOut = meta.timeout === true || isTimeoutText(message);
  if (input.tool === "shell") {
    if (meta.timeout === true) return { title: "Command timed out", message, hint: TIMEOUT_HINT };
    const exit = typeof meta.exit === "number" ? meta.exit : undefined;
    if (exit !== undefined && exit !== 0) return { title: `Command failed (exit ${exit})`, message, ...(timedOut ? { hint: TIMEOUT_HINT } : {}) };
  }
  const title = `${input.tool} failed`;
  if (timedOut) return { title: input.tool === "shell" ? "Command timed out" : title, message, hint: TIMEOUT_HINT };
  if (input.tool === "edit" && isEditMiss(message)) return { title, message, hint: EDIT_HINT };
  if (input.tool === "webfetch" || input.tool === "websearch") return { title, message, hint: FETCH_HINT };
  return { title, message };
}
