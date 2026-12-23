import { posix, win32 } from "node:path"

export interface BinaryLocation {
  isPackaged: boolean
  resourcesPath: string
  /** The desktop/ directory (app path in development). */
  appPath: string
  platform: NodeJS.Platform
  env: Record<string, string | undefined>
}

/** Where the bellu executable lives: BELLU_BIN, the resources directory, or the repo's dist/. */
export function resolveBinaryPath(loc: BinaryLocation): string {
  const win = loc.platform === "win32"
  const exe = win ? "bellu.exe" : "bellu"
  // Join with the target platform's separator, so the result does not depend on the OS running this code.
  const join = win ? win32.join : posix.join
  const override = loc.env.BELLU_BIN?.trim()
  if (override) return override
  if (loc.isPackaged) return join(loc.resourcesPath, "bin", exe)
  return join(loc.appPath, "..", "dist", exe)
}
