import {defineConfig} from "@playwright/test";

export default defineConfig({
  testDir: "./integration_tests/browser",
  timeout: 30000,
  expect: {timeout: 8000},
  fullyParallel: true,
  workers: process.env.CI ? 2 : 3,
  retries: 0,
  use: {
    browserName: "chromium",
    channel: process.env.PLAYWRIGHT_CHANNEL || undefined,
    viewport: {width: 1280, height: 900},
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
});
