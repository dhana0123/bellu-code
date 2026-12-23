import { execFileSync } from "node:child_process"
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { _electron as electron, expect, test, type ElectronApplication, type Page } from "@playwright/test"
import pixelmatch from "pixelmatch"
import { PNG } from "pngjs"

// Runs the built desktop app (pnpm build first) against a scripted fake provider.
// On Linux CI run it under xvfb: xvfb-run -a pnpm e2e

const desktop = resolve(__dirname, "..")
const root = resolve(desktop, "..")
const exe = process.platform === "win32" ? "bellu.exe" : "bellu"

function serverProcesses(port: string): string[] {
  if (process.platform === "win32") return []
  try {
    return execFileSync("pgrep", ["-f", `bellu serve --hostname 127.0.0.1 --port ${port}`], { encoding: "utf8" })
      .split("\n")
      .filter(Boolean)
  } catch {
    return [] // pgrep exits 1 when nothing matches
  }
}

async function appWindow(app: ElectronApplication): Promise<Page> {
  const deadline = Date.now() + 60_000
  while (Date.now() < deadline) {
    for (const w of app.windows()) if (w.url().startsWith("http://127.0.0.1:")) return w
    await new Promise((r) => setTimeout(r, 200))
  }
  throw new Error(`the main window did not open; windows: ${JSON.stringify(app.windows().map((w) => w.url()))}`)
}

// A screenshot of the Home column (brand, location, composer, Basic strip, suggestions), with the composer's action
// group on the right blanked to white.
async function homeShot(p: Page): Promise<{ png: PNG }> {
  const box = await p.evaluate(() => {
    const col = document.querySelector('[data-screen="Home"] > div') as HTMLElement
    const kids = Array.from(col.children).map((k) => k.getBoundingClientRect()).filter((r) => r.height > 0)
    const composer = document.querySelector('[data-component="prompt-composer"]')!.getBoundingClientRect()
    const send = (document.querySelector('[data-component="prompt-composer"] [aria-label="Send"], [data-component="prompt-composer"] [aria-label="Voice mode"]') as HTMLElement).getBoundingClientRect()
    const c = col.getBoundingClientRect()
    const top = Math.floor(Math.min(...kids.map((r) => r.top)))
    const bottom = Math.ceil(Math.max(...kids.map((r) => r.bottom)))
    return {
      clip: { x: Math.floor(c.left), y: top, width: Math.ceil(c.width), height: bottom - top },
      blank: {
        x: Math.floor(composer.left + composer.width / 2 - c.left),
        y: Math.floor(send.top - 4 - top),
        w: Math.ceil(composer.width / 2),
        h: Math.ceil(send.height + 8),
      },
    }
  })
  const png = PNG.sync.read(await p.screenshot({ animations: "disabled", clip: box.clip }))
  for (let y = Math.max(0, box.blank.y); y < Math.min(png.height, box.blank.y + box.blank.h); y++) {
    for (let x = Math.max(0, box.blank.x); x < Math.min(png.width, box.blank.x + box.blank.w); x++) {
      png.data.fill(255, (y * png.width + x) * 4, (y * png.width + x) * 4 + 4)
    }
  }
  return { png }
}

test("shows the app, sends a message, rejects unauthenticated requests and leaves no server behind", async () => {
  const home = mkdtempSync(join(tmpdir(), "bellu-desktop-e2e-"))
  // BELLU_DESKTOP_EXECUTABLE runs a packaged app (for example dist/linux-unpacked/bellu-code), which then uses
  // its bundled server binary. Without it, the built sources in out/ run with build/bin/bellu.
  const packaged = process.env.BELLU_DESKTOP_EXECUTABLE
  const app = await electron.launch({
    ...(packaged ? { executablePath: packaged, args: ["--no-sandbox"] } : { args: [desktop, "--no-sandbox"] }),
    env: {
      ...process.env,
      HOME: home,
      XDG_CONFIG_HOME: join(home, ".config"),
      XDG_DATA_HOME: join(home, ".local", "share"),
      XDG_STATE_HOME: join(home, ".local", "state"),
      XDG_CACHE_HOME: join(home, ".cache"),
      BELLU_BIN: packaged ? "" : join(desktop, "build", "bin", exe),
      BELLU_DISABLE_MODELS_FETCH: "1",
      BELLU_PARITY_PROVIDER: "fake",
      BELLU_PARITY_PROVIDER_SCRIPT: join(root, "testdata", "fixtures", "provider", "one-tool-call.json"),
      BELLU_PARITY_SEED_DIR: join(root, "testdata", "fixtures", "seed"),
      BELLU_DESKTOP_NO_UPDATE: "1",
    },
  })
  let port = ""
  try {
    const page = await appWindow(app)
    port = new URL(page.url()).port
    expect(await page.title()).toBe("Bellu Code")

    // The bridge exists, and exposes only the documented methods.
    const bridge = await page.evaluate(() => {
      const b = (window as unknown as { belluDesktop?: Record<string, unknown> }).belluDesktop
      return b ? Object.keys(b).sort() : null
    })
    expect(bridge).toEqual(
      [
        "checkUpdate", "getMenuStyle", "installUpdate", "onOpenProject", "onUpdateStatus", "onWebAction", "openDirectory",
        "openExternal", "platform", "runAction", "setMenuStyle", "showItemInFolder", "version",
      ].sort(),
    )
    // Node and Electron objects stay out of the page.
    expect(await page.evaluate(() => typeof (window as unknown as { require?: unknown }).require)).toBe("undefined")
    expect(await page.evaluate(() => typeof (window as unknown as { process?: unknown }).process)).toBe("undefined")

    // The page itself is authenticated, and a request without the credential is not.
    const bare = await fetch(`http://127.0.0.1:${port}/api/info`)
    expect(bare.status).toBe(401)
    const inPage = await page.evaluate(async () => (await fetch("/api/info")).status)
    expect(inPage).toBe(200)

    // Same UI as the browser: the Home content in the desktop window matches Home in a plain Chromium window (no
    // preload, no bridge) at the same size. Only the Home column is compared: the desktop app adds its own window bar
    // above the page, and it offers no voice input (no speech service), so the composer's action group on the right
    // (model, mic, send) is blanked in both shots. Playwright's own Chromium build is not available on every Linux
    // release, so the plain window is opened by Electron, which ships the same Chromium engine.
    await page.getByLabel("Prompt").waitFor()
    const plainUrl = page.url()
    const plainPromise = app.waitForEvent("window", (w) => w !== page)
    await app.evaluate(({ BrowserWindow }, url) => {
      for (const w of BrowserWindow.getAllWindows()) w.setContentSize(1280, 800)
      const plain = new BrowserWindow({ useContentSize: true, width: 1280, height: 800, show: true, webPreferences: { sandbox: true, contextIsolation: true } })
      void plain.loadURL(url)
    }, plainUrl)
    const plain = await plainPromise
    await plain.getByLabel("Prompt").waitFor()
    for (const p of [page, plain]) {
      await p.evaluate(() => document.fonts.ready)
      await p.mouse.move(0, 0)
    }
    await new Promise((r) => setTimeout(r, 500))
    const [shotDesktop, shotPlain] = await Promise.all([homeShot(page), homeShot(plain)])
    const a = shotDesktop.png
    const b = shotPlain.png
    expect([a.width, a.height]).toEqual([b.width, b.height])
    const diff = new PNG({ width: a.width, height: a.height })
    const changed = pixelmatch(a.data, b.data, diff.data, a.width, a.height, { threshold: 0.1 })
    const ratio = changed / (a.width * a.height)
    // Kept for review on every run (test-results/ is git-ignored).
    mkdirSync(join(desktop, "test-results"), { recursive: true })
    writeFileSync(join(desktop, "test-results", "home-desktop.png"), PNG.sync.write(a))
    writeFileSync(join(desktop, "test-results", "home-browser.png"), PNG.sync.write(b))
    writeFileSync(join(desktop, "test-results", "home-diff.png"), PNG.sync.write(diff))
    console.log(`home screenshot: ${a.width}x${a.height}, ${changed} pixels differ (${(ratio * 100).toFixed(3)}%)`)
    expect(ratio, `${changed} of ${a.width * a.height} pixels differ`).toBeLessThanOrEqual(0.001)
    await plain.close()

    // Send a message from Home and see the scripted reply.
    const prompt = page.getByLabel("Prompt")
    await prompt.click()
    await prompt.fill("reply with the word pong")
    await page.getByRole("button", { name: "Send" }).click()
    // The reply arrives over the event stream, which carries the credential too.
    await expect(page.locator("main")).toContainText("I will list the files.", { timeout: 60_000 })

    // Links to other origins do not open a window in the app.
    const before = app.windows().length
    await page.evaluate(() => window.open("https://example.com"))
    await new Promise((r) => setTimeout(r, 500))
    expect(app.windows().length).toBe(before)
    expect(page.url().startsWith(`http://127.0.0.1:${port}`)).toBe(true)
  } finally {
    await app.close().catch(() => {})
  }

  // Quitting stops the server.
  const deadline = Date.now() + 15_000
  while (serverProcesses(port).length > 0 && Date.now() < deadline) await new Promise((r) => setTimeout(r, 250))
  expect(serverProcesses(port)).toEqual([])
  rmSync(home, { recursive: true, force: true })
})
