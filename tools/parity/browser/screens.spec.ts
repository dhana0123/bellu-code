// Browser checks of the Parity_Suite: one check per Main_Screen (Requirement
// 20.2), each against the running Bellu_Server with the `fake` provider and the
// seeded fixtures. Every title contains the screen name; the runner maps a
// result to its screen by that name.
//
// Each check also compares the labels and controls of its screen with the
// recorded Reference_Repo inventory in reference-inventory/<screen>.json
// (Requirement 16.5). The inventories hold the labels after the allowed
// replacement of Forbidden_Identifiers. Run with BELLU_PARITY_RECORD=1 to write
// them instead of comparing.
import { expect, test, type Page } from "@playwright/test";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const inventoryDir = join(here, "reference-inventory");
const record = process.env.BELLU_PARITY_RECORD === "1";
/** The New_Project root; the server runs in <root>/testdata/fixtures, so project paths start with it. */
const root = resolve(here, "..", "..", "..");

interface Inventory {
  /** Distinct visible text labels, in document order. */
  labels: string[];
  /** Interactive controls (buttons, links, inputs, tabs, menus), in document order. */
  controls: { role: string; label: string }[];
}

/** Digits, generated ids and the checkout location vary between runs; they are not labels. */
const stable = (text: string) =>
  text
    .split(root)
    .join("<root>")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/\b(ses|msg|prt|prj|per)_[A-Za-z0-9]+/g, "$1_ID")
    .replace(/\d+/g, "#");

async function inventory(page: Page): Promise<Inventory> {
  const raw = await page.evaluate(() => {
    const visible = (el: Element) => {
      const box = (el as HTMLElement).getBoundingClientRect();
      const style = getComputedStyle(el);
      return box.width > 0 && box.height > 0 && style.visibility !== "hidden" && style.display !== "none";
    };
    // Relative ages ("now", "5m") depend on when the check runs, not on the screen.
    const textOf = (el: Element) => {
      if (!el.querySelector("[data-slot=age]")) return el.textContent ?? "";
      const copy = el.cloneNode(true) as Element;
      copy.querySelectorAll("[data-slot=age]").forEach((n) => n.remove());
      return copy.textContent ?? "";
    };
    const labelOf = (el: Element) =>
      el.getAttribute("aria-label") ||
      (el as HTMLInputElement).placeholder ||
      textOf(el) ||
      (el as HTMLInputElement).value ||
      "";
    const role = (el: Element) =>
      el.getAttribute("role") || (el.tagName === "A" ? "link" : el.tagName === "INPUT" ? `input:${(el as HTMLInputElement).type}` : el.tagName.toLowerCase());
    const controls = [...document.querySelectorAll("button, a[href], input, select, textarea, [role=tab], summary")]
      .filter(visible)
      .map((el) => ({ role: role(el), label: labelOf(el) }));
    const labels = [...document.querySelectorAll("h1, h2, h3, label, th, legend, button, a[href], [role=tab], summary, [data-slot=empty], [role=status]")]
      .filter(visible)
      .map(textOf);
    return { controls, labels };
  });
  const seen = new Set<string>();
  const labels: string[] = [];
  for (const text of raw.labels.map(stable)) {
    if (text && !seen.has(text)) {
      seen.add(text);
      labels.push(text);
    }
  }
  return { labels, controls: raw.controls.map((c) => ({ role: c.role, label: stable(c.label) })).filter((c) => c.label || c.role) };
}

async function matchesReference(page: Page, screen: string) {
  const actual = await inventory(page);
  const file = join(inventoryDir, `${screen.toLowerCase()}.json`);
  if (record) {
    mkdirSync(inventoryDir, { recursive: true });
    writeFileSync(file, JSON.stringify({ screen, viewport: "1440x900", recordedFrom: process.env.BELLU_PARITY_RECORD_SOURCE ?? "bellu-code", ...actual }, null, 2) + "\n");
    return;
  }
  const expected = JSON.parse(readFileSync(file, "utf8")) as Inventory;
  expect(actual.labels, `${screen}: visible text labels`).toEqual(expected.labels);
  expect(actual.controls, `${screen}: interactive controls in order`).toEqual(expected.controls);
}

// Regression for the browser "Bad Request" report (task 3.2, Requirements 12.3, 12.5):
// creating a session from /new-session, with or without a title, answers 201 and navigates.
for (const title of ["Regression session", ""]) {
  test(`Sessions: creating a session ${title ? "with" : "without"} a title returns 201 and navigates`, async ({ page }) => {
    await page.goto("/new-session");
    if (title) await page.getByLabel("Session title").fill(title);
    const created = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/session");
    await page.getByRole("button", { name: "Create session" }).click();
    expect((await created).status()).toBe(201);
    await expect(page).toHaveURL(/\/session\//);
    await expect(page.getByRole("alert")).toHaveCount(0);
  });
}
test("Sessions: a new session runs an agent turn and shows exactly one tool call", async ({ page }) => {
  await page.goto("/new-session");
  await page.getByLabel("Session title").fill("Parity session");
  await page.getByRole("button", { name: "Create session" }).click();
  await expect(page).toHaveURL(/\/session\//);

  await page.getByLabel("Prompt").fill("List the Python files");
  await page.getByLabel("Prompt").press("Enter");

  // The glob tool asks for permission first; the check allows it once.
  await page.getByRole("button", { name: "Allow once" }).click();

  // The tool call is shown once its result is in; the final answer ends the turn.
  const tools = page.locator('[data-part="tool"]');
  await expect(tools).toHaveCount(1);
  await expect(tools.first()).toHaveAttribute("data-status", "completed");
  await expect(page.locator("[data-timeline]")).toContainText("Done.");
  await expect(tools).toHaveCount(1);
  await expect(page.getByRole("alert")).toHaveCount(0);
  await matchesReference(page, "Sessions");
});

test("Findings: the list shows a finding and opening it shows the detail view", async ({ page }) => {
  await page.goto("/security/findings");
  const row = page.locator("[data-finding]").first();
  await expect(row).toBeVisible();
  await expect(row).toContainText("lodash");
  // The rebuilt list opens a finding from the focusable table row itself.
  await row.click();
  const detail = page.locator('[data-slot="dock-finding"]');
  await expect(detail).toBeVisible();
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("lodash");
  await expect(detail.locator('[data-region="evidence"]')).toContainText("package.json");
  await matchesReference(page, "Findings");
});

test("BOM: the BOM view opens and shows a component", async ({ page }) => {
  await page.goto("/security/bom");
  const component = page.locator("[data-component-id]").first();
  await expect(component).toBeVisible();
  await expect(component).toContainText("lodash");
  await expect(page.getByRole("tab", { name: "SBOM" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "AI-BOM" })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Cloud-BOM" })).toBeVisible();
  await matchesReference(page, "BOM");
});

test("Scanners: the list shows a scanner and a started scan is running or completed", async ({ page }) => {
  await page.goto("/security/scanners");
  const rows = page.getByRole("table", { name: "Scanners" }).locator("tbody tr");
  await expect(rows.first()).toBeVisible();
  await matchesReference(page, "Scanners");

  const start = page.getByRole("button", { name: /^(Start scan|Scanning)$/ });
  await expect(start).toBeEnabled();
  await start.click();
  // Running: the button reads "Scanning" and the "Scan progress" bar shows.
  // Completed: an engine card reports the state "ran", or the project is idle again.
  await expect
    .poll(
      async () => {
        if (await page.locator('[data-engine][data-state="failed"]').count()) return "error";
        if (await page.getByRole("progressbar", { name: "Scan progress" }).count()) return "running";
        if ((await start.textContent())?.trim() === "Scanning") return "running";
        if (await page.locator('[data-engine][data-state="ran"]').count()) return "completed";
        return "waiting";
      },
      { timeout: 60_000, intervals: [100, 250, 500] },
    )
    .toMatch(/^(running|completed)$/);
});

test("Settings: the Settings and Skills screens open and list their sections without an error", async ({ page }) => {
  await page.goto("/settings/general");
  const nav = page.getByRole("tablist", { name: "Settings" });
  for (const name of ["General", "Providers", "MCP", "Skills", "Saved approvals"]) {
    await expect(nav.getByRole("tab", { name })).toBeVisible();
  }
  await expect(page.getByRole("alert")).toHaveCount(0);
  await nav.getByRole("tab", { name: "Skills" }).click();
  await expect(page).toHaveURL(/\/settings\/skills/);
  await expect(page.getByRole("region", { name: "Skills" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Skills" })).toBeVisible();
  await expect(page.locator('[data-page="skills"]')).not.toContainText("Loading skills");
  await expect(page.locator('[data-component="server-unreachable"], [data-page="skills"] [role=alert]')).toHaveCount(0);
  await matchesReference(page, "Settings");
});
