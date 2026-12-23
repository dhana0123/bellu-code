// Timeline width (Req 14.2–14.5): the store sets data-timeline-width on the
// document root at import and on every change, app.css maps the attribute to
// one shared --container-session token, and the Timeline content and the
// Composer column both size from that token.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";
const src = join(__dirname, "..");
const read = (p: string) => readFileSync(join(src, p), "utf8");
const SETTINGS_KEY = "bellu.timeline.v1";
const WIDTHS = ["focused", "comfortable", "wide"] as const;
/** The --container-session value app.css gives each timelineWidth. */
function tokenValues(css: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of css.matchAll(/:root(\[data-timeline-width="(\w+)"\])?\s*\{\s*--container-session:\s*([^;]+);\s*\}/g)) {
    out[m[2] ?? "comfortable"] = m[3].trim();
  }
  return out;
}
describe("width token in app.css (Req 14.4, 14.5)", () => {
  const values = tokenValues(read("styles/app.css"));
  it("defines 688px for Comfortable (default), 560px for Focused and 960px for Wide", () => {
    expect(values).toEqual({ comfortable: "688px", focused: "560px", wide: "960px" });
  });
  it("keeps Focused below and Wide above Comfortable", () => {
    const px = (v: string) => Number.parseInt(v, 10);
    expect(px(values.focused)).toBeLessThan(px(values.comfortable));
    expect(px(values.wide)).toBeGreaterThan(px(values.comfortable));
  });
});
describe("session screen columns (Req 14.4)", () => {
  const screen = read("session/screen.tsx");
  it("sizes the Timeline content from the shared token", () => {
    const contentClass = /<Timeline\s+contentClass="([^"]+)"/.exec(screen)?.[1] ?? "";
    expect(contentClass.split(/\s+/)).toContain("max-w-(--container-session)");
  });
  it("sizes the Composer column from the same token", () => {
    // The column that holds the Composer is the last element using the token before <Composer.
    const composerAt = screen.indexOf("<Composer");
    expect(composerAt).toBeGreaterThan(-1);
    const before = screen.slice(0, composerAt);
    const classes = [...before.matchAll(/class="([^"]*max-w-[^"]*)"/g)].map((m) => m[1]);
    expect(classes.at(-1)?.split(/\s+/)).toContain("max-w-(--container-session)");
  });
  it("uses no other max-w width on either column", () => {
    const tokenUses = [...screen.matchAll(/max-w-\(--container-session\)/g)].length;
    expect(tokenUses).toBeGreaterThanOrEqual(2);
    expect(screen).not.toMatch(/max-w-\[688px\]|max-w-3xl/);
  });
});
describe("data-timeline-width attribute (Req 14.2, 14.3)", () => {
  beforeEach(() => {
    delete document.documentElement.dataset.timelineWidth;
    localStorage.clear();
  });
  it("entry.tsx imports the settings store before calling render", () => {
    const entry = read("entry.tsx");
    const importAt = entry.indexOf('import "./session/logic/timeline-settings"');
    expect(importAt).toBeGreaterThan(-1);
    expect(importAt).toBeLessThan(entry.indexOf("render("));
  });
  it.each(WIDTHS)("sets %s on the root at import, before anything renders", async (w) => {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify({ timelineWidth: w }));
    vi.resetModules();
    await import("./logic/timeline-settings");
    expect(document.documentElement.dataset.timelineWidth).toBe(w);
  });
  it("updates the attribute synchronously on every change, without a reload", async () => {
    vi.resetModules();
    const { updateTimelineSettings } = await import("./logic/timeline-settings");
    expect(document.documentElement.dataset.timelineWidth).toBe("comfortable");
    for (const w of ["wide", "focused", "comfortable"] as const) {
      updateTimelineSettings((s) => ({ ...s, timelineWidth: w }));
      expect(document.documentElement.dataset.timelineWidth).toBe(w);
    }
  });
});
