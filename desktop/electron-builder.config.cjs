// electron-builder configuration. Run through `pnpm pack` (scripts/build.ts), which builds the
// bellu binary into build/bin first.
const signMac = Boolean(process.env.CSC_LINK && process.env.APPLE_TEAM_ID)

/** @type {import("electron-builder").Configuration} */
module.exports = {
  appId: "ai.bellucode.desktop",
  productName: "Bellu Code",
  executableName: "bellu-code",
  copyright: "Copyright (c) 2025 Bellu Technologies Pvt Ltd",
  asar: true,
  artifactName: "bellu-code-${version}-${os}-${arch}.${ext}",
  directories: { output: "dist", buildResources: "resources" },
  files: ["out/**", "package.json"],
  // The server binary stays outside app.asar so it can be executed.
  extraResources: [{ from: "build/bin", to: "bin" }],
  protocols: [{ name: "Bellu Code", schemes: ["bellu"] }],
  mac: {
    category: "public.app-category.developer-tools",
    target: ["dmg", "zip"],
    icon: "resources/icon.png",
    hardenedRuntime: true,
    gatekeeperAssess: false,
    ...(signMac ? { notarize: true } : { identity: null }),
  },
  win: {
    target: ["nsis"],
    icon: "resources/icon.png",
  },
  nsis: {
    oneClick: false,
    allowToChangeInstallationDirectory: true,
  },
  linux: {
    target: ["AppImage", "deb"],
    icon: "resources/icon.png",
    category: "Development",
    syncDesktopName: true,
    synopsis: "AI coding agent and security workspace",
    maintainer: "Bellu Technologies Pvt Ltd <hello@bellu.ai>",
    desktop: { entry: { MimeType: "x-scheme-handler/bellu;" } },
  },
  // Update feed baked into app-update.yml. The default reads the latest*.yml files attached to the
  // GitHub releases of the public repo; BELLU_DESKTOP_UPDATE_URL switches to a generic host and
  // BELLU_DESKTOP_UPDATE_URL=none builds an app that never checks. electron-builder never uploads
  // anything itself (scripts/build.mts passes --publish never); the release workflow does.
  publish: feed(process.env.BELLU_DESKTOP_UPDATE_URL),
}

function feed(url) {
  if (url === "none") return null
  if (url) return [{ provider: "generic", url }]
  return [{ provider: "github", owner: "dhana0123", repo: "bellu-code", releaseType: "release" }]
}
