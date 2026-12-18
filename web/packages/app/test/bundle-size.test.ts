// @vitest-environment node
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import { describe, expect, it } from "vitest";

// Requirements 1.4, 13.3, 13.6: the JavaScript loaded for the initial route
// (entry script plus modulepreloads in index.html) stays under 400 KB gzip.
// Runs against the output of `vite build`; `make web` builds first, then runs it.
const dist = join(dirname(fileURLToPath(import.meta.url)), "..", "dist");
const LIMIT = 400 * 1024;

function initialScripts(html: string): string[] {
  const urls = new Set<string>();
  for (const m of html.matchAll(/<(?:script|link)\b[^>]*>/g)) {
    const tag = m[0];
    const isScript = tag.startsWith("<script") && /type="module"/.test(tag);
    const isPreload = /rel="modulepreload"/.test(tag);
    if (!isScript && !isPreload) continue;
    const url = /(?:src|href)="([^"]+)"/.exec(tag)?.[1];
    if (url?.endsWith(".js")) urls.add(url);
  }
  return [...urls];
}

describe.skipIf(!existsSync(join(dist, "index.html")))("bundle size", () => {
  it("keeps initial route JavaScript under 400 KB gzip", () => {
    const files = initialScripts(readFileSync(join(dist, "index.html"), "utf8"));
    expect(files.length).toBeGreaterThan(0);
    const total = files.reduce(
      (sum, f) => sum + gzipSync(readFileSync(join(dist, f.replace(/^\//, ""))), { level: 9 }).length,
      0,
    );
    expect(total, `initial JS gzip ${(total / 1024).toFixed(1)} KB`).toBeLessThanOrEqual(LIMIT);
  });
});
