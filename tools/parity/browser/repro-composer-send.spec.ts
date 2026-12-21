// Reproduces "the composer does not send": types into the home composer,
// presses send, then types a follow-up in the opened session. Logs console
// errors, page errors and every /api call.
import { expect, test } from "@playwright/test";

test("home composer sends a prompt and the session composer a follow-up", async ({ page }) => {
  const errors: string[] = [];
  const calls: string[] = [];
  page.on("console", (m) => m.type() === "error" && errors.push("console: " + m.text()));
  page.on("pageerror", (e) => errors.push("pageerror: " + e.message));
  page.on("response", (res) => {
    const u = new URL(res.url());
    if (u.pathname.startsWith("/api/") && !u.pathname.endsWith("/event")) calls.push(`${res.request().method()} ${u.pathname} ${res.status()}`);
  });
  await page.goto("/");
  await page.waitForTimeout(1500);
  const box = page.getByLabel("Prompt");
  await box.click();
  await box.fill("reply with the word pong");
  console.log("SEND BUTTON", await page.getByRole("button", { name: "Send" }).count(), "disabled:",
    await page.getByRole("button", { name: "Send" }).isDisabled().catch(() => "n/a"));
  await page.getByRole("button", { name: "Send" }).click();
  await page.waitForTimeout(6000);
  console.log("URL after home send:", page.url());
  console.log("TEXT", (await page.locator("main").innerText()).slice(0, 600));
  if (page.url().includes("/session/")) {
    const follow = page.getByLabel("Prompt");
    await follow.fill("now say ping");
    await follow.press("Enter");
    await page.waitForTimeout(6000);
    console.log("TEXT2", (await page.locator("main").innerText()).slice(0, 800));
  }
  console.log("CALLS", JSON.stringify(calls, null, 1));
  console.log("ERRORS", JSON.stringify(errors, null, 1));
  expect(calls.some((c) => c.startsWith("POST /api/session "))).toBe(true);
});
