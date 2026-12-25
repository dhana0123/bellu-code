import type { HighlightRequest, HighlightResponse } from "./highlight-protocol";

export interface HighlightClient {
  /** Highlighted HTML, or null when the language is unsupported or highlighting fails. */
  highlight(code: string, lang: string): Promise<string | null>;
  dispose(): void;
}

export interface HighlightClientOptions {
  create?: () => Worker | undefined;
  timeoutMs?: number;
  fallback?: (code: string, lang: string) => Promise<string | null>;
}

/** Main-thread fallback, loaded on demand so the highlighter core stays out of the entry chunk. */
const lazyHighlight = (code: string, lang: string) => import("./highlight").then((m) => m.highlight(code, lang));
const CACHE_LIMIT = 200;
const DEFAULT_TIMEOUT_MS = 5000;

function defaultCreate(): Worker | undefined {
  if (typeof Worker === "undefined") return undefined;
  return new Worker(new URL("./highlight-worker.ts", import.meta.url), { type: "module" });
}

interface Pending {
  key: string;
  code: string;
  lang: string;
  timer: ReturnType<typeof setTimeout>;
  resolve: (html: string | null) => void;
}

export function createHighlightClient(opts: HighlightClientOptions = {}): HighlightClient {
  const create = opts.create ?? defaultCreate;
  const timeoutMs = opts.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const fallback = opts.fallback ?? lazyHighlight;
  const cache = new Map<string, string>();
  const pending = new Map<number, Pending>();
  let worker: Worker | undefined;
  let started = false;
  let failed = false;
  let seq = 0;

  const remember = (key: string, html: string) => {
    if (cache.size >= CACHE_LIMIT) cache.delete(cache.keys().next().value as string);
    cache.set(key, html);
  };

  const viaFallback = async (key: string, code: string, lang: string) => {
    const html = await fallback(code, lang);
    if (html !== null) remember(key, html);
    return html;
  };

  const settle = (id: number, html: string | null | undefined) => {
    const p = pending.get(id);
    if (!p) return;
    pending.delete(id);
    clearTimeout(p.timer);
    if (typeof html === "string") {
      remember(p.key, html);
      p.resolve(html);
    } else if (html === null) {
      p.resolve(null);
    } else {
      void viaFallback(p.key, p.code, p.lang).then(p.resolve);
    }
  };

  const fail = () => {
    failed = true;
    worker?.terminate();
    worker = undefined;
    for (const id of [...pending.keys()]) settle(id, undefined);
  };

  const start = (): Worker | undefined => {
    if (failed) return undefined;
    if (started) return worker;
    started = true;
    try {
      const w = create();
      if (!w) {
        failed = true;
        return undefined;
      }
      w.addEventListener("message", (e: MessageEvent<HighlightResponse>) => {
        const r = e.data;
        settle(r.id, r.error !== undefined ? undefined : (r.html ?? null));
      });
      w.addEventListener("error", fail);
      worker = w;
    } catch {
      failed = true;
    }
    return worker;
  };

  return {
    highlight(code, lang) {
      const key = `${lang}\u0000${code}`;
      const hit = cache.get(key);
      if (hit !== undefined) return Promise.resolve(hit);
      const w = start();
      if (!w) return viaFallback(key, code, lang);
      return new Promise<string | null>((resolve) => {
        const id = ++seq;
        const timer = setTimeout(() => {
          // A worker that misses the deadline is treated as broken for later calls too.
          fail();
        }, timeoutMs);
        pending.set(id, { key, code, lang, timer, resolve });
        const req: HighlightRequest = { id, code, lang };
        try {
          w.postMessage(req);
        } catch {
          fail();
        }
      });
    },
    dispose() {
      worker?.terminate();
      worker = undefined;
      failed = true;
      for (const [id, p] of [...pending]) {
        pending.delete(id);
        clearTimeout(p.timer);
        p.resolve(null);
      }
    },
  };
}

let shared: HighlightClient | undefined;

/** Lazily created client shared by all code blocks. */
export function getHighlightClient(): HighlightClient {
  shared ??= createHighlightClient();
  return shared;
}
