import { test } from "@playwright/test";
test("layout", async ({ page, request }) => {
  const list = await (await request.get("/api/session")).json();
  const id = (list.data ?? list)[0].id;
  await page.setViewportSize({ width: 1024, height: 580 });
  await page.goto(`/session/${id}`);
  await page.waitForTimeout(2500);
  const info = await page.evaluate(() => {
    const r = (sel: string) => { const e = document.querySelector(sel) as HTMLElement | null; if (!e) return null; const b = e.getBoundingClientRect(); return { top: Math.round(b.top), h: Math.round(b.height), sh: e.scrollHeight, ch: e.clientHeight }; };
    const chain: string[] = [];
    let e: HTMLElement | null = document.querySelector("[data-timeline]");
    while (e) { const b = e.getBoundingClientRect(); chain.push(`${e.tagName}.${(e.className||"").toString().slice(0,60)} h=${Math.round(b.height)} sh=${e.scrollHeight}`); e = e.parentElement; }
    return { shellMain: r("main > div > div.min-h-0"), section: r("[data-screen=Session]"), timeline: r("[data-timeline]"), composer: r("[data-component=composer]"), chain };
  });
  console.log(JSON.stringify(info, null, 1));
  await page.screenshot({ path: "/home/ubuntu/gotmp/layout.png" });
  await page.locator("[data-timeline]").evaluate((el) => { el.scrollTop = el.scrollHeight / 2; el.dispatchEvent(new Event("scroll")); });
  await page.waitForTimeout(400);
  await page.screenshot({ path: "/home/ubuntu/gotmp/layout-scrolled.png" });
});
