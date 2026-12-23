import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";

// Requirements 1.6, 3.8, 14.1, 14.2: layout comes from Tailwind classes and
// colours come from tokens.css, never from inline styles or hex literals.
const root = resolve(__dirname, "../..");
const dirs = [join(root, "app/src"), join(root, "ui/src/components")];

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    return statSync(p).isDirectory() ? walk(p) : [p];
  });
}
const files = dirs.flatMap(walk).filter((f) => /\.(tsx?|css)$/.test(f) && !/\.test\./.test(f));
const rel = (f: string) => relative(root, f);

// Allowed `style=` usages (file -> the exact style expression permitted).
const STYLE_ALLOWED: Record<string, string[]> = {
  // Progress bar fill width is a runtime value and cannot be a static class.
  "ui/src/components/progress.tsx": ["style={{ width: `${pct()}%` }}"],
  // Exit animation duration comes from a TS constant; this is timing, not layout.
  "ui/src/components/toast.tsx": ['style={{ "transition-duration": `${TOAST_EXIT_MS}ms` }}'],
  // The loader's size and each cell's animation step are CSS custom properties set from props.
  "ui/src/components/iso-loader.tsx": ['style={{ "--iso-size": `${local.size ?? 16}px`', 'style={{ "--iso-step": c.row + c.col }}'],
};

// Hex colour exemption: the Logo SVG brand fills in logo.tsx are fixed brand
// colours (#FF4A23 tile, black glyph) that must not follow the theme tokens.
const HEX_EXEMPT = new Set(["ui/src/components/logo.tsx"]);

describe("source rules", () => {
  it("scans a non-empty set of files", () => {
    expect(files.length).toBeGreaterThan(10);
  });

  it("uses no inline style= attributes except the documented ones", () => {
    const hits: string[] = [];
    for (const f of files) {
      const allowed = STYLE_ALLOWED[rel(f)] ?? [];
      readFileSync(f, "utf8").split("\n").forEach((line, i) => {
        if (/\bstyle=/.test(line) && !allowed.some((a) => line.includes(a))) hits.push(`${rel(f)}:${i + 1}`);
      });
    }
    expect(hits).toEqual([]);
  });

  it("has no hex colour literals outside tokens.css", () => {
    const hits: string[] = [];
    for (const f of files) {
      if (f.endsWith("tokens.css") || HEX_EXEMPT.has(rel(f))) continue;
      readFileSync(f, "utf8").split("\n").forEach((line, i) => {
        if (/#[0-9a-fA-F]{3,8}\b/.test(line)) hits.push(`${rel(f)}:${i + 1}`);
      });
    }
    expect(hits).toEqual([]);
  });

  // Requirements 15.1, 15.3, 15.4: retired host, old message and legacy path.
  it("contains no retired CVE host, message or legacy checkout path", () => {
    const forbidden = ["No CVE database installed", "cve.bellu.dev", "/home/ubuntu/" + "bellucode"];
    const all = readdirSync(root)
      .map((p) => join(root, p, "src"))
      .filter((d) => { try { return statSync(d).isDirectory(); } catch { return false; } })
      .flatMap(walk)
      .filter((f) => /\.(tsx?|css)$/.test(f) && !/\.test\./.test(f));
    const hits: string[] = [];
    for (const f of all) {
      const text = readFileSync(f, "utf8");
      for (const s of forbidden) if (text.includes(s)) hits.push(`${rel(f)}: ${s}`);
    }
    expect(hits).toEqual([]);
  });
});
