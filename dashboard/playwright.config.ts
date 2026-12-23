import { defineConfig } from "@playwright/test";

import { api, compose, site } from "./e2e/target";

const standalone = process.env.APU_E2E_STANDALONE === "true";

export default defineConfig({
  testDir: "./e2e",
  workers: 1,
  timeout: compose ? 120_000 : 240_000,
  expect: { timeout: 15_000 },
  use: {
    baseURL: site,
    locale: "es-BO",
    channel: process.env.APU_E2E_BROWSER || undefined,
    // Never retain enrollment secrets, recovery codes or invitation links.
    trace: "off",
    screenshot: "off",
    video: "off",
  },
  webServer: compose ? undefined : {
    command: standalone ? "node .next/standalone/server.js" : "pnpm exec next dev --webpack -H 127.0.0.1 -p 3101",
    url: site,
    reuseExistingServer: false,
    timeout: 120_000,
    env: {
      NEXT_PUBLIC_API_BASE_URL: api, APU_INTERNAL_API_URL: api, NEXT_TELEMETRY_DISABLED: "1",
      ...(standalone ? { HOSTNAME: "127.0.0.1", PORT: "3101" } : {}),
    },
  },
});
