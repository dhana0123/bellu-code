import { RequestError, type ScanRoot, type StartProjectBody, type StartProjectResult } from "@bellucode/client";
import { classifyTrigger } from "./outcome";

/** True unless the scan root of `dir` has `autoScan` explicitly set to false. */
export const autoScanAllows = (roots: readonly ScanRoot[], dir: string): boolean =>
  roots.find((r) => r.path === dir)?.autoScan ?? true;

export interface OpenScanInput {
  /** Starts a project scan; rejects on transport or server failure. */
  scan: (body: StartProjectBody) => Promise<StartProjectResult>;
  /** Current scan roots, read at each call. */
  rootsOf: () => readonly ScanRoot[];
  /** The engines the user kept checked for `dir`; undefined or empty runs every enabled engine. */
  engines?: (dir: string) => readonly string[] | undefined;
  log?: (message: string, detail?: unknown) => void;
}

export interface OpenScan {
  /** Requests a scan for a newly opened project. Never throws. */
  openProject(dir: string, options?: { missing?: boolean }): Promise<void>;
}

/**
 * Auto-scan on project open. Asks at most once per directory per session, stops for the
 * rest of the session once the scanner is unavailable, and asks again after `queue_full`
 * or a transport failure.
 */
export function createOpenScan(input: OpenScanInput): OpenScan {
  const asked = new Set<string>();
  let disabled = false;
  const log = input.log ?? ((message, detail) => console.warn(message, detail));
  return {
    async openProject(dir, options) {
      if (disabled || dir === "" || asked.has(dir) || options?.missing === true) return;
      if (!autoScanAllows(input.rootsOf(), dir)) return;
      asked.add(dir);
      let result: StartProjectResult | unknown;
      try {
        const engines = input.engines?.(dir);
        const body: StartProjectBody = { directory: dir, force: false };
        if (engines && engines.length > 0) body.engines = [...engines];
        result = await input.scan(body);
      } catch (err) {
        result = err;
      }
      const outcome = classifyTrigger(result);
      const transport = outcome.type === "failed" && result instanceof Error && !(result instanceof RequestError);
      switch (outcome.type) {
        case "unavailable":
          disabled = true;
          return;
        case "queue_full":
          asked.delete(dir);
          return;
        case "failed":
        case "invalid":
          if (transport) asked.delete(dir);
          log(`auto-scan failed for ${dir}`, result);
          return;
        default:
          return;
      }
    },
  };
}
