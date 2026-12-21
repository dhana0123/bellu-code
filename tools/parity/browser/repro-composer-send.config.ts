import { defineConfig } from "@playwright/test";
import { fileURLToPath } from "node:url";

const here = fileURLToPath(new URL(".", import.meta.url));

export default defineConfig({
  testDir: here,
  testMatch: "repro-composer-send.spec.ts",
  outputDir: `${here}/test-results-repro`,
  timeout: 90_000,
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  use: { baseURL: process.env.BELLU_REPRO_URL ?? "http://localhost:3000", viewport: { width: 1440, height: 900 } },
});
