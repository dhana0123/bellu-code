import { test } from "@playwright/test";
import { createRequire } from "node:module";
const { transformSync } = createRequire(import.meta.url)("/home/ubuntu/bellu-code-next/web/node_modules/.pnpm/esbuild@0.28.2/node_modules/esbuild/lib/main.js");
import { readFileSync } from "node:fs";
const gen = "/home/ubuntu/bellu-code-next/web/packages/client/src/gen/";
test("context meter", async ({ page, request }) => {
  for (const f of ["operations", "decode"]) {
    await page.route(`**/client/src/gen/${f}.ts*`, (r) => {
      const js = transformSync(readFileSync(gen + f + ".ts", "utf8"), { loader: "ts", format: "esm" }).code
        .replace(/from "\.\/(\w+)(\.ts)?"/g, (_m: string, n: string) => `from "/@fs${gen}${n}.ts"`);
      return r.fulfill({ body: js, contentType: "application/javascript" });
    });
  }
  const list = await (await request.get("/api/session")).json();
  const id = (list.data ?? list)[0].id;
  await page.route("**/api/session/*/context", (r) => r.fulfill({ json: { model: "anthropic/claude-haiku-4-5", limit: 200000, used: 21000, measured: true,
    parts: [{ kind: "system", tokens: 1700 }, { kind: "tools", tokens: 4400 }, { kind: "rules", tokens: 2200 }, { kind: "skills", tokens: 2100 },
      { kind: "mcp", tokens: 4000 }, { kind: "subagents", tokens: 1500 }, { kind: "conversation", tokens: 5100 }] } }));
  page.on("request", (q) => q.url().includes("context") && console.log("REQ", q.url()));
  page.on("console", (m) => (m.type() === "error" || m.type() === "warning") && console.log("CONSOLE", m.text()));
  await page.setViewportSize({ width: 1024, height: 600 });
  await page.goto(`/session/${id}`);
  await page.waitForTimeout(2000);
  await page.getByRole("button", { name: /Context/ }).click();
  await page.waitForTimeout(600);
  await page.screenshot({ path: "/home/ubuntu/gotmp/context.png" });
});
