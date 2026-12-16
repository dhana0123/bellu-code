// Playwright configuration of the Parity_Suite browser checks. The runner
// (tools/parity) starts `bellu serve` and passes its address and credentials in
// BELLU_PARITY_URL, BELLU_PARITY_USER, BELLU_PARITY_PASSWORD; failure
// screenshots go to BELLU_PARITY_SCREENSHOTS.
import { defineConfig } from "@playwright/test";
import { fileURLToPath } from "node:url";

const here = fileURLToPath(new URL(".", import.meta.url));
const url = process.env.BELLU_PARITY_URL ?? "http://127.0.0.1:4096";
const shots = process.env.BELLU_PARITY_SCREENSHOTS ?? `${here}/test-results`;

export default defineConfig({
  testDir: here,
  testMatch: "screens.spec.ts",
  outputDir: shots,
  // One check per Main_Screen, each limited to 120 s (Requirement 20.4). The
  // checks share one seeded server and run one after the other.
  timeout: 120_000,
  expect: { timeout: 30_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["json"]],
  use: {
    baseURL: url,
    viewport: { width: 1440, height: 900 },
    // The server answers 401 without a Basic challenge for API routes, so the
    // credentials go on every request of the page, event stream included.
    extraHTTPHeaders: {
      Authorization:
        "Basic " + Buffer.from(`${process.env.BELLU_PARITY_USER ?? ""}:${process.env.BELLU_PARITY_PASSWORD ?? ""}`).toString("base64"),
    },
    screenshot: "only-on-failure",
  },
});
