// Ordered build: web app -> embed -> Go binary -> Electron code -> (optionally) installers.
//   node scripts/build.mts [--package] [--skip-web]
// BELLU_TARGET (e.g. linux-x64, darwin-arm64, windows-x64) picks the target; the default is this machine.
// BELLU_VERSION is stamped into the binary and the app.
import { spawnSync } from "node:child_process"
import { cpSync, existsSync, mkdirSync, readFileSync, rmSync } from "node:fs"
import { dirname, join, resolve } from "node:path"
import { fileURLToPath } from "node:url"
import { assertBinary, hostTarget, parseTarget } from "./check-binary.mts"

const desktop = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const root = resolve(desktop, "..")
const web = join(root, "web")
const args = new Set(process.argv.slice(2))
const target = process.env.BELLU_TARGET ? parseTarget(process.env.BELLU_TARGET) : hostTarget()
const version = process.env.BELLU_VERSION || (JSON.parse(readFileSync(join(desktop, "package.json"), "utf8")) as { version: string }).version
const exe = target.os === "windows" ? "bellu.exe" : "bellu"

function run(cmd: string, argv: string[], cwd: string, env: Record<string, string> = {}): void {
  console.log(`\n$ ${cmd} ${argv.join(" ")}   (in ${cwd})`)
  // On Windows the command runs through cmd.exe, which joins argv with spaces and loses the boundaries,
  // so an argument containing whitespace (like -ldflags "-s -w ...") must be quoted explicitly.
  const win = process.platform === "win32"
  const spawnArgs = win ? argv.map((a) => (/\s/.test(a) ? `"${a.replace(/"/g, '\\"')}"` : a)) : argv
  const r = spawnSync(cmd, spawnArgs, { cwd, stdio: "inherit", env: { ...process.env, ...env }, shell: win })
  if (r.status !== 0) {
    console.error(`\nbuild failed: ${cmd} ${argv.join(" ")}`)
    process.exit(r.status ?? 1)
  }
}

console.log(`Building Bellu Code desktop ${version} for ${target.os}-${target.arch}`)

// 1. The web app.
if (!args.has("--skip-web")) {
  run("pnpm", ["install", "--frozen-lockfile"], web)
  run("pnpm", ["run", "build"], web) // runs clientgen, then every package's build
}
const webDist = join(web, "packages", "app", "dist")
if (!existsSync(join(webDist, "index.html"))) {
  console.error(`the web app is not built: ${webDist}/index.html is missing`)
  process.exit(1)
}

// 2. Embed it where the embedweb build tag expects it.
const embed = join(root, "internal", "webui", "dist")
rmSync(embed, { recursive: true, force: true })
mkdirSync(embed, { recursive: true })
cpSync(webDist, embed, { recursive: true })

// 3. The Go binary for the target.
const outDir = join(desktop, "build", "bin")
rmSync(outDir, { recursive: true, force: true })
mkdirSync(outDir, { recursive: true })
const goos = target.os
const goarch = target.arch === "x64" ? "amd64" : "arm64"
run(
  "go",
  ["build", "-trimpath", "-tags", "embedweb", "-ldflags", `-s -w -X main.version=${version}`, "-o", join(outDir, exe), "./cmd/bellu"],
  root,
  { GOOS: goos, GOARCH: goarch, CGO_ENABLED: "0" },
)

// 3b. bellu-scan next to bellu, where bellu looks for it at run time (same layout as the CLI release).
// BELLU_SCAN_BIN points at a prebuilt binary; otherwise a host build in bellu-scan/target/release is used.
const scanExe = target.os === "windows" ? "bellu-scan.exe" : "bellu-scan"
const hostScan = join(root, "bellu-scan", "target", "release", scanExe)
const scanSrc = process.env.BELLU_SCAN_BIN || (target.os === hostTarget().os && target.arch === hostTarget().arch ? hostScan : "")
if (scanSrc && existsSync(scanSrc)) {
  assertBinary(scanSrc, target)
  cpSync(scanSrc, join(outDir, scanExe))
  console.log(`\nbundled ${scanSrc}`)
} else {
  console.warn(`\nskipped: bellu-scan (set BELLU_SCAN_BIN or build ${hostScan}); the Scanners screen will report it as not installed`)
}

// 4. The Electron main and preload code.
run("npx", ["electron-vite", "build"], desktop)

// 5. The binary must exist and match the target before anything is packaged.
assertBinary(join(outDir, exe), target)
console.log(`\nchecked ${join(outDir, exe)}: ${target.os}-${target.arch}`)

// 6. Installers.
if (args.has("--package")) {
  const flag = target.os === "windows" ? "--win" : target.os === "darwin" ? "--mac" : "--linux"
  const signing = {
    mac: Boolean(process.env.CSC_LINK && process.env.APPLE_TEAM_ID),
    win: Boolean(process.env.CSC_LINK || process.env.WIN_CSC_LINK),
  }
  if (target.os === "darwin" && !signing.mac) console.warn("skipped: macOS signing and notarization (CSC_LINK, APPLE_TEAM_ID not set)")
  if (target.os === "windows" && !signing.win) console.warn("skipped: Windows signing (CSC_LINK / WIN_CSC_LINK not set)")
  if (process.env.BELLU_DESKTOP_UPDATE_URL === "none") console.warn("skipped: update feed (BELLU_DESKTOP_UPDATE_URL=none), so the app will not self-update")
  if (target.os === "darwin" && !signing.mac) console.warn("unsigned macOS build: the app will notify about updates instead of installing them")
  run(
    "npx",
    [
      "electron-builder", flag, `--${target.arch}`, "--config", "electron-builder.config.cjs", "--publish", "never",
      `-c.extraMetadata.version=${version}`,
      // Read by the updater: an unsigned Mac app cannot install updates (Squirrel.Mac checks the signature).
      `-c.extraMetadata.belluMacSigned=${target.os === "darwin" && signing.mac}`,
    ],
    desktop,
    signing.mac || signing.win ? {} : { CSC_IDENTITY_AUTO_DISCOVERY: "false" },
  )
}
