// Playwright configuration for a11y.spec.ts. BELLU_A11Y_URL is the address of a
// seeded `bellu serve`; BELLU_PARITY_USER / BELLU_PARITY_PASSWORD are its credentials.
import { defineConfig } from "@playwright/test";
import { fileURLToPath } from "node:url";
const here = fileURLToPath(new URL(".", import.meta.url));
export default defineConfig({
  testDir: here,
  testMatch: "a11y.spec.ts",
  outputDir: `${here}/test-results-a11y`,
  timeout: 120_000,
  expect: { timeout: 30_000 },
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  use: {
    baseURL: process.env.BELLU_A11Y_URL ?? "http://127.0.0.1:4096",
    viewport: { width: 1440, height: 900 },
    extraHTTPHeaders: {
      Authorization:
        "Basic " + Buffer.from(`${process.env.BELLU_PARITY_USER ?? "bellucode"}:${process.env.BELLU_PARITY_PASSWORD ?? "parity-password"}`).toString("base64"),
    },
  },
});
