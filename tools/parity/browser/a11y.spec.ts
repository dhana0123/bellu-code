// Accessibility checks (Requirements 2.5, 3.4, 13.5): every Main_Screen, in the
// light and the dark scheme, has no serious or critical axe-core violation.
// Run: BELLU_A11Y_URL=<seeded server> playwright test -c a11y.config.ts
import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
const SCHEME_KEY = "bellucode-color-scheme";
const screens: { name: string; path: string; ready: (page: Page) => Promise<unknown> }[] = [
  { name: "Home", path: "/", ready: (p) => p.locator("main, [data-page]").first().waitFor() },
  { name: "New session", path: "/new-session", ready: (p) => p.getByLabel("Session title").waitFor() },
  { name: "Findings", path: "/security/findings", ready: (p) => p.locator("[data-finding]").first().waitFor() },
  { name: "BOM", path: "/security/bom", ready: (p) => p.locator("[data-component-id]").first().waitFor() },
  { name: "Scanners", path: "/security/scanners", ready: (p) => p.getByRole("table", { name: "Scanners" }).locator("tbody tr").first().waitFor() },
  { name: "Settings", path: "/settings/general", ready: (p) => p.getByRole("tablist", { name: "Settings" }).waitFor() },
];
async function audit(page: Page, label: string, scheme: string) {
  await page.waitForTimeout(500); // let transitions and lazy panels settle
  expect(await page.evaluate(() => document.documentElement.classList.contains("dark"))).toBe(scheme === "dark");
  const { violations } = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
  const bad = violations.filter((v) => v.impact === "serious" || v.impact === "critical");
  expect(
    bad.map((v) => ({
      id: v.id,
      impact: v.impact,
      nodes: v.nodes.slice(0, 5).map((n) => `${n.target.join(" ")} :: ${n.failureSummary?.split("\n").slice(0, 2).join(" ")}`),
    })),
    `${label} (${scheme})`,
  ).toEqual([]);
}
for (const scheme of ["light", "dark"] as const) {
  test.describe(scheme, () => {
    test.beforeEach(async ({ page }) => {
      await page.addInitScript(([k, v]) => localStorage.setItem(k, v), [SCHEME_KEY, scheme]);
    });
    for (const s of screens) {
      test(`${s.name} has no serious or critical violations`, async ({ page }) => {
        await page.goto(s.path);
        await s.ready(page);
        await audit(page, s.name, scheme);
      });
    }
    test("Session has no serious or critical violations", async ({ page }) => {
      await page.goto("/new-session");
      await page.getByLabel("Session title").fill("A11y session");
      await page.getByRole("button", { name: "Create session" }).click();
      await expect(page).toHaveURL(/\/session\//);
      await page.getByLabel("Prompt").waitFor();
      await audit(page, "Session", scheme);
    });
  });
}
