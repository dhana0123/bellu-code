import { join } from "node:path"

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
  const exe = loc.platform === "win32" ? "bellu.exe" : "bellu"
  const override = loc.env.BELLU_BIN?.trim()
  if (override) return override
  if (loc.isPackaged) return join(loc.resourcesPath, "bin", exe)
  return join(loc.appPath, "..", "dist", exe)
}
