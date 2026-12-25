import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import solid from "vite-plugin-solid";
import { defineConfig } from "vitest/config";

// BELLU_DEV_PROXY=http://127.0.0.1:4096 forwards API calls to a running
// `bellu serve` so the browser stays same-origin during development.
const proxyTarget = process.env.BELLU_DEV_PROXY;

export default defineConfig({
  plugins: [tailwindcss(), solid()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
    conditions: ["development", "browser"],
  },
  server: {
    port: 3000,
    proxy: proxyTarget
      ? { "/api": { target: proxyTarget, changeOrigin: true, ws: true } }
      : undefined,
  },
  worker: { format: "es" },
  build: { target: "esnext", sourcemap: true, assetsDir: "_assets" },
  test: {
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}", "src/**/*.test.{ts,tsx}"],
  },
});
