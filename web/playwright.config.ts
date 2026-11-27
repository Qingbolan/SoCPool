import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  use: {
    baseURL: process.env.SOCPOOL_BASE_URL || "http://localhost:8080",
    viewport: { width: 1440, height: 1060 },
    headless: true,
    screenshot: "only-on-failure",
    trace: "off",
  },
  reporter: "list",
  outputDir: "../artifacts/browser",
});
