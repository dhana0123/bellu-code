import { existsSync } from "node:fs"
import path from "node:path"

// Source runs use the binary built in packages/process-daemon (script/build.sh); compiled CLIs replace
// this module with the embedded binary. Without either, binary.bun.ts falls back to bellucode-terminal on PATH.
const rustTarget = (() => {
  const arch = process.arch === "arm64" ? "aarch64" : process.arch === "x64" ? "x86_64" : undefined
  if (!arch) return undefined
  if (process.platform === "darwin") return `${arch}-apple-darwin`
  if (process.platform === "win32") return `${arch}-pc-windows-msvc`
  if (process.platform === "linux") return `${arch}-unknown-linux-gnu`
  return undefined
})()
const file = rustTarget
  ? path.resolve(
      import.meta.dirname,
      "../../../process-daemon/target",
      rustTarget,
      "release",
      process.platform === "win32" ? "bellucode-terminal.exe" : "bellucode-terminal",
    )
  : undefined

const binding: string | { readonly path: string; readonly version: string; readonly sha256: string } | undefined =
  file && existsSync(file) ? file : undefined

export default binding
