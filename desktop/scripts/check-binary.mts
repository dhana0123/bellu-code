import { closeSync, openSync, readSync, statSync } from "node:fs"

export type Os = "linux" | "darwin" | "windows"
export type Arch = "x64" | "arm64"
export interface Target {
  os: Os
  arch: Arch
}

/** Reads the executable header and says which OS and CPU the file was built for. */
export function inspectHeader(buf: Buffer): Target | null {
  if (buf.length < 64) return null
  // ELF
  if (buf[0] === 0x7f && buf[1] === 0x45 && buf[2] === 0x4c && buf[3] === 0x46) {
    const machine = buf.readUInt16LE(18)
    if (machine === 0x3e) return { os: "linux", arch: "x64" }
    if (machine === 0xb7) return { os: "linux", arch: "arm64" }
    return null
  }
  // Mach-O 64-bit, little endian
  if (buf.readUInt32LE(0) === 0xfeedfacf) {
    const cpu = buf.readUInt32LE(4)
    if (cpu === 0x01000007) return { os: "darwin", arch: "x64" }
    if (cpu === 0x0100000c) return { os: "darwin", arch: "arm64" }
    return null
  }
  // PE
  if (buf[0] === 0x4d && buf[1] === 0x5a) {
    const pe = buf.readUInt32LE(0x3c)
    if (pe + 6 > buf.length || buf.readUInt32LE(pe) !== 0x00004550) return null
    const machine = buf.readUInt16LE(pe + 4)
    if (machine === 0x8664) return { os: "windows", arch: "x64" }
    if (machine === 0xaa64) return { os: "windows", arch: "arm64" }
    return null
  }
  return null
}

/** Throws unless `file` exists and was built for `target`. */
export function assertBinary(file: string, target: Target): void {
  let size: number
  try {
    size = statSync(file).size
  } catch {
    throw new Error(`the bellu binary is missing: ${file}`)
  }
  if (size < 1024 * 1024) throw new Error(`the bellu binary is too small to be real (${size} bytes): ${file}`)
  const fd = openSync(file, "r")
  const head = Buffer.alloc(4096)
  try {
    readSync(fd, head, 0, head.length, 0)
  } finally {
    closeSync(fd)
  }
  const found = inspectHeader(head)
  if (!found) throw new Error(`${file} is not a supported executable`)
  if (found.os !== target.os || found.arch !== target.arch) {
    throw new Error(`${file} was built for ${found.os}-${found.arch}, but the target is ${target.os}-${target.arch}`)
  }
}

/** "linux-x64" → { os: "linux", arch: "x64" }. Accepts "win32"/"windows" and "amd64". */
export function parseTarget(text: string): Target {
  const [o, a] = text.split("-")
  const os: Os | undefined = o === "linux" ? "linux" : o === "darwin" || o === "mac" ? "darwin" : o === "win32" || o === "windows" ? "windows" : undefined
  const arch: Arch | undefined = a === "x64" || a === "amd64" ? "x64" : a === "arm64" ? "arm64" : undefined
  if (!os || !arch) throw new Error(`unknown target "${text}" (use linux-x64, darwin-arm64, windows-x64 …)`)
  return { os, arch }
}

export function hostTarget(): Target {
  const os: Os = process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux"
  const arch: Arch = process.arch === "arm64" ? "arm64" : "x64"
  return { os, arch }
}
