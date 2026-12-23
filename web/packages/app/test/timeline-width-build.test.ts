// @vitest-environment node
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
// Smoke test for Req 14.4, 14.5 against the output of `vite build`: Tailwind
// emits the max-w-(--container-session) utility used by the Timeline and the
// Composer, and the built CSS keeps the three width token values.
// Skipped when there is no build; `make web` builds first, then runs it.
const assets = join(dirname(fileURLToPath(import.meta.url)), "..", "dist", "_assets");
const cssFiles = existsSync(assets) ? readdirSync(assets).filter((f) => f.endsWith(".css")) : [];
const css = cssFiles.map((f) => readFileSync(join(assets, f), "utf8")).join("\n");
const compact = css.replace(/\s+/g, "");
describe.skipIf(cssFiles.length === 0)("timeline width in the built CSS", () => {
  it("emits the shared max-width utility", () => {
    expect(compact).toContain(".max-w-\\(--container-session\\){max-width:var(--container-session)");
  });
  it("keeps the 688px default and the 560px and 960px overrides", () => {
    expect(compact).toMatch(/:root\{--container-session:688px/);
    expect(compact).toMatch(/:root\[data-timeline-width=(focused|"focused")\]\{--container-session:560px/);
    expect(compact).toMatch(/:root\[data-timeline-width=(wide|"wide")\]\{--container-session:960px/);
  });
});
