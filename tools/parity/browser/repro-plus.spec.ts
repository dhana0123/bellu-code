import { test } from "@playwright/test";
test("plus menu", async ({ page, request }) => {
  const list = await (await request.get("/api/session")).json();
  const id = (list.data ?? list)[0].id;
  await page.setViewportSize({ width: 1024, height: 600 });
  await page.goto(`/session/${id}`);
  await page.waitForTimeout(2000);
  await page.getByRole("button", { name: "Add context" }).click();
  await page.waitForTimeout(600);
  await page.screenshot({ path: "/home/ubuntu/gotmp/plus-main.png" });
  await page.getByText("MCP servers").click();
  await page.waitForTimeout(800);
  await page.screenshot({ path: "/home/ubuntu/gotmp/plus-mcp.png" });
});
