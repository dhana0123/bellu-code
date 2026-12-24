import { createRequester, createScansApi, type ScanRoot, type ScansApi, type StartProjectBody } from "@bellucode/client";
import { savedEngines } from "./engine-choice";
import { createOpenScan, type OpenScan } from "./open-scan";

export interface ShellOpenScanOptions {
  /** The scans client; a client without `roots` or `startProject` makes every call a no-op. */
  api?: Pick<Partial<ScansApi>, "roots" | "startProject">;
  /** How long fetched roots stay fresh, in milliseconds. */
  ttlMs?: number;
  now?: () => number;
  /** The engine choice of a directory; defaults to the one saved by the Scanners page. */
  engines?: (dir: string) => readonly string[] | undefined;
  log?: (message: string, detail?: unknown) => void;
}

const TTL_MS = 30_000;

/**
 * The open-scan hook for the shell. Roots are fetched lazily at each call and cached briefly; a missing
 * scans API or a failed fetch counts as "no roots", so the scan is still requested and nothing throws.
 */
export function createShellOpenScan(options: ShellOpenScanOptions = {}): OpenScan {
  const getApi = () => options.api ?? createScansApi(createRequester({ baseUrl: "" }));
  const now = options.now ?? Date.now;
  const ttl = options.ttlMs ?? TTL_MS;
  let roots: readonly ScanRoot[] = [];
  let fetchedAt = Number.NEGATIVE_INFINITY;
  let pending: Promise<void> | undefined;
  const refresh = async () => {
    if (now() - fetchedAt < ttl) return;
    pending ??= (async () => {
      try {
        const api = getApi();
        if (typeof api.roots === "function") roots = (await api.roots()).items ?? [];
      } catch {
        roots = [];
      } finally {
        fetchedAt = now();
        pending = undefined;
      }
    })();
    await pending;
  };
  const inner = createOpenScan({
    scan: (body: StartProjectBody) => {
      const api = getApi();
      if (typeof api.startProject !== "function") return Promise.reject(new Error("scans API is not available"));
      return api.startProject(body);
    },
    rootsOf: () => roots,
    engines: options.engines ?? ((dir) => savedEngines(dir)),
    log: options.log,
  });
  return {
    async openProject(dir, opts) {
      try {
        if (dir === "" || opts?.missing === true) return;
        await refresh();
        await inner.openProject(dir, opts);
      } catch {
        /* never throws */
      }
    },
  };
}
