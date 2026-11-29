import { createHash } from "node:crypto"
import { readFile, stat } from "node:fs/promises"
import path from "node:path"

export type BellucodeTerminalAsset = {
  readonly source: string
  readonly version: string
  readonly sha256: string
}

type Target = {
  readonly platform: string
  readonly arch: string
  readonly libc?: "glibc" | "musl"
}

// bellucode-terminal is built from source in packages/process-daemon (it is not published to npm).
// Build it for a target with packages/process-daemon/script/build.sh <rust-target> before building the CLI.
const crate = path.resolve(import.meta.dirname, "../../process-daemon")

const RUST_TARGETS: Record<string, string> = {
  "darwin-arm64": "aarch64-apple-darwin",
  "darwin-x64": "x86_64-apple-darwin",
  "linux-arm64-glibc": "aarch64-unknown-linux-gnu",
  "linux-arm64-musl": "aarch64-unknown-linux-musl",
  "linux-x64-glibc": "x86_64-unknown-linux-gnu",
  "linux-x64-musl": "x86_64-unknown-linux-musl",
  "win32-arm64": "aarch64-pc-windows-msvc",
  "win32-x64": "x86_64-pc-windows-msvc",
}

export async function resolveBellucodeTerminal(target: Target): Promise<BellucodeTerminalAsset | undefined> {
  if (target.platform !== "darwin" && target.platform !== "linux" && target.platform !== "win32") return undefined
  if (target.arch !== "arm64" && target.arch !== "x64") return undefined

  const key = [target.platform, target.arch, target.platform === "linux" ? (target.libc ?? "glibc") : undefined]
    .filter(Boolean)
    .join("-")
  const rustTarget = RUST_TARGETS[key]
  const local = process.env.BELLUCODE_TERMINAL_BIN
  if (local && (target.platform !== process.platform || target.arch !== process.arch))
    throw new Error("BELLUCODE_TERMINAL_BIN can only be embedded in a build for the current platform and architecture")
  const binary = target.platform === "win32" ? "bellucode-terminal.exe" : "bellucode-terminal"
  const source = local ? path.resolve(local) : path.join(crate, "target", rustTarget, "release", binary)
  const built = await stat(source).catch(() => undefined)
  if (!built?.isFile())
    throw new Error(
      `bellucode-terminal is not built for ${key}: ${source}\nRun: packages/process-daemon/script/build.sh ${rustTarget}`,
    )

  return {
    source,
    version: local ? "local" : await crateVersion(),
    sha256: createHash("sha256")
      .update(await readFile(source))
      .digest("hex"),
  }
}

async function crateVersion() {
  const manifest = await readFile(path.join(crate, "Cargo.toml"), "utf8")
  const version = manifest.match(/^version\s*=\s*"([^"]+)"/m)?.[1]
  if (!version) throw new Error("Cannot read the bellucode-terminal version from packages/process-daemon/Cargo.toml")
  return version
}
