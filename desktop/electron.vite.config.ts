import { resolve } from "node:path"
import { defineConfig } from "electron-vite"

// Only the main and preload code is compiled. The window shows the web app that
// the bellu server serves, so there is no renderer build here.
export default defineConfig({
  main: {
    build: {
      rollupOptions: { input: { index: resolve(__dirname, "src/main/index.ts") } },
    },
  },
  preload: {
    build: {
      // A sandboxed preload must be one CommonJS file with no imports but "electron".
      rollupOptions: {
        input: { index: resolve(__dirname, "src/preload/index.ts") },
        output: { format: "cjs", entryFileNames: "[name].js" },
      },
    },
  },
})
