// Reproduces the browser "Bad Request" on session creation (task 3.1). Opens
// /new-session, types into the title input, submits, and logs the request URL,
// headers (Origin included), body, response status and response body of every
// /api call. Run: BELLU_REPRO_URL=<url> playwright test -c repro-session-create.config.ts
// Optional: BELLU_REPRO_TITLE (typed text, empty allowed), BELLU_REPRO_PASSWORD sends Basic auth (user "bellucode") on every request.
import { expect, test } from "@playwright/test";

interface Entry {
  method: string;
  url: string;
  requestHeaders: Record<string, string>;
  requestBody: string | null;
  status: number;
  responseBody: string;
}

test("new-session creates a session through the browser", async ({ page, baseURL }) => {
  const password = process.env.BELLU_REPRO_PASSWORD;
  if (password) {
    await page.route("**/api/**", (route) =>
      route.continue({
        headers: { ...route.request().headers(), authorization: "Basic " + Buffer.from(`bellucode:${password}`).toString("base64") },
      }),
    );
  }
  const log: Entry[] = [];
  const failed: string[] = [];
  page.on("requestfailed", (r) => failed.push(`${r.url()} ${r.failure()?.errorText ?? ""}`));
  page.on("response", async (res) => {
    const req = res.request();
    const path = new URL(req.url()).pathname;
    if (!path.startsWith("/api/") || path.endsWith("/event")) return;
    let responseBody = "";
    try {
      responseBody = (await res.text()).slice(0, 500);
    } catch {
      responseBody = "<unreadable>";
    }
    log.push({
      method: req.method(),
      url: req.url(),
      requestHeaders: await req.allHeaders(),
      requestBody: req.postData(),
      status: res.status(),
      responseBody,
    });
  });
  await page.goto("/new-session");
  // BELLU_REPRO_TITLE="" leaves the input empty (the server then names the session).
  const title = process.env.BELLU_REPRO_TITLE ?? "repro prompt";
  if (title) await page.getByLabel("Session title").fill(title);
  await page.getByRole("button", { name: "Create session" }).click();
  await page.waitForTimeout(3000);
  console.log("BASE", baseURL, "FINAL URL", page.url());
  console.log(JSON.stringify(log, null, 2));
  console.log("FAILED", JSON.stringify(failed));
  console.log("ALERTS", JSON.stringify(await page.getByRole("alert").allInnerTexts()));
  const creates = log.filter((e) => e.method === "POST" && new URL(e.url).pathname === "/api/session");
  expect(creates.length).toBeGreaterThan(0);
  expect(creates[0]?.status).toBe(201);
  expect(page.url()).toMatch(/\/session\//);
});
