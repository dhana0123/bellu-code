/** Pure logic for a provider connection form after a failed save (Requirement 4.5). */

export type FormField = { name: string; value: string; secret: boolean };
export type FieldMap = Record<string, { value: string; secret: boolean }>;

export type FailedConnect<F> = { fields: F; message: string };

/** A plain, non-empty reason for a failure. Accepts strings, Errors, or objects with a `message`. */
export function failureMessage(err: unknown): string {
  const fallback = "The connection failed.";
  if (typeof err === "string") return err.trim() || fallback;
  if (err && typeof err === "object") {
    const body = (err as { body?: { error?: { message?: unknown } } }).body;
    const fromBody = body?.error?.message;
    if (typeof fromBody === "string" && fromBody.trim()) return fromBody.trim();
    const message = (err as { message?: unknown }).message;
    if (typeof message === "string" && message.trim()) return message.trim();
  }
  return fallback;
}

/**
 * Form state after a failed connect: every secret field is emptied, all other
 * fields keep their values. The input is not mutated.
 */
export function afterFailedConnect(fields: FormField[], error: unknown): FailedConnect<FormField[]>;
export function afterFailedConnect(fields: FieldMap, error: unknown): FailedConnect<FieldMap>;
export function afterFailedConnect(fields: FormField[] | FieldMap, error: unknown): FailedConnect<FormField[] | FieldMap> {
  const message = failureMessage(error);
  if (Array.isArray(fields)) {
    return { fields: fields.map((f) => (f.secret ? { ...f, value: "" } : { ...f })), message };
  }
  const next: FieldMap = {};
  for (const [name, f] of Object.entries(fields)) next[name] = f.secret ? { ...f, value: "" } : { ...f };
  return { fields: next, message };
}
