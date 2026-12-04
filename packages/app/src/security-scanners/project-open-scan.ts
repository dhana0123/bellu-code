import { ClientError } from "@bellucode/client/promise"

/** What a failed project scan request means for the next one (Requirements 33.13, 33.14). */
export type ProjectScanFailure =
  /** 200 `{skipped: true}`: the content is unchanged. The generated client models one success status (202) and throws the 200. */
  | "skipped"
  /** 404 (the `security_scanners` flag is off) or 409 `scanner_unavailable`: stop asking this server. */
  | "disabled"
  /** The queue was full or the server did not answer: the directory may be asked again. */
  | "retry"
  /** Anything else, such as a path the server rejects. Logged, never shown. */
  | "failed"

const statusOf = (error: unknown): number | undefined => {
  if (!(error instanceof ClientError) || error.reason !== "UnexpectedStatus") return undefined
  const cause: unknown = error.cause
  return typeof cause === "object" && cause !== null && "status" in cause && typeof cause.status === "number"
    ? cause.status
    : undefined
}

export function classifyProjectScanFailure(error: unknown): ProjectScanFailure {
  const status = statusOf(error)
  if (status === 200) return "skipped"
  if (status === 404) return "disabled"
  if (error instanceof ClientError) return error.reason === "Transport" ? "retry" : "failed"
  if (typeof error !== "object" || error === null) return "failed"
  if ("_tag" in error && error._tag === "NotFoundError") return "disabled"
  if ("_tag" in error && error._tag === "ConflictError") {
    const code = "code" in error ? error.code : undefined
    return code === "queue_full" ? "retry" : "disabled"
  }
  return "failed"
}

/**
 * Starts a project scan the first time a directory is opened. The call is fire-and-forget: it never throws, never
 * waits for the scan and never shows an error. A directory is asked once per session unless the queue was full or the
 * server did not answer. After a 404 or `scanner_unavailable` the server is not asked again.
 */
export function createProjectOpenScan(input: {
  scan: (directory: string) => Promise<unknown>
  log?: (message: string, error: unknown) => void
}) {
  const asked = new Set<string>()
  const log = input.log ?? ((message, error) => console.warn(`[project-scan] ${message}`, error))
  let disabled = false
  return (directory: string) => {
    if (disabled || directory === "" || asked.has(directory)) return
    asked.add(directory)
    void Promise.resolve()
      .then(() => input.scan(directory))
      .then(
        () => undefined,
        (error: unknown) => {
          const failure = classifyProjectScanFailure(error)
          if (failure === "disabled") disabled = true
          else if (failure === "retry") asked.delete(directory)
          else if (failure === "failed") log(`scan of ${directory} failed`, error)
        },
      )
  }
}
