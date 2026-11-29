import { sentryVitePlugin } from "@sentry/vite-plugin"
import { fileURLToPath } from "node:url"
import { defineConfig } from "vite"
import desktopPlugin, { channel } from "./vite.js"
import { icons } from "./vite.icons"
import { serviceWorker } from "./vite.pwa"

const sentry =
  process.env.SENTRY_AUTH_TOKEN && process.env.SENTRY_ORG && process.env.SENTRY_PROJECT
    ? sentryVitePlugin({
        authToken: process.env.SENTRY_AUTH_TOKEN,
        org: process.env.SENTRY_ORG,
        project: process.env.SENTRY_PROJECT,
        telemetry: false,
        release: {
          name: process.env.SENTRY_RELEASE ?? process.env.VITE_SENTRY_RELEASE,
        },
        sourcemaps: {
          assets: "./dist/**",
          filesToDeleteAfterUpload: "./dist/**/*.map",
        },
      })
    : false

// Opt-in dev proxy: BELLUCODE_DEV_PROXY=http://127.0.0.1:4096 forwards API calls to a password-protected server and
// adds Basic auth on the Vite side, so the browser stays same-origin and never sees the password.
const devProxyTarget = process.env.BELLUCODE_DEV_PROXY
const devProxyAuth = process.env.BELLUCODE_PASSWORD
  ? { Authorization: `Basic ${Buffer.from(`bellucode:${process.env.BELLUCODE_PASSWORD}`).toString("base64")}` }
  : undefined
const devProxy = devProxyTarget
  ? Object.fromEntries(
      ["/api", "/auth"].map((path) => [
        path,
        { target: devProxyTarget, changeOrigin: true, ws: true, headers: devProxyAuth },
      ]),
    )
  : undefined

export default defineConfig({
  plugins: [
    desktopPlugin,
    icons(channel),
    serviceWorker(fileURLToPath(new URL("./dist", import.meta.url))),
    sentry,
  ] as any,
  server: {
    host: "0.0.0.0",
    allowedHosts: true,
    port: 3000,
    proxy: devProxy,
  },
  build: {
    ...(process.env.VITE_BELLUCODE_TEST_FIXTURES === "1"
      ? {
          rolldownOptions: {
            input: [
              "index.html",
              "e2e/utils/settings-wsl.html",
              "e2e/utils/app-direction.html",
              "e2e/utils/windows-menu.html",
            ],
          },
        }
      : {}),
    assetsDir: "_assets",
    target: "esnext",
    sourcemap: true,
  },
})
