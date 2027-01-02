// Minimal Playwright configuration for VM-only headless verification (Q.5 / Q.6).
// Intentionally avoids importing '@playwright/test' so root `tsc --noEmit` stays clean
// without adding Playwright to package.json; execute strictly on the project VM.
import process from 'node:process';

const isCI = Boolean(process.env.CI);
const envBrowserArgs = process.env.PLAYWRIGHT_BROWSER_ARGS?.split(/\s+/).filter(Boolean) ?? [];

const config = {
  testDir: './tests/e2e',
  fullyParallel: !isCI,
  forbidOnly: isCI,
  retries: isCI ? 1 : 0,
  workers: process.env.CI ? 1 : undefined,
  timeout: 30_000,
  reporter: 'list',
  use: {
    baseURL: process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:5173',
    headless: true,
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
    launchOptions: {
      args:
        envBrowserArgs.length > 0
          ? envBrowserArgs
          : [
              '--disable-gpu',
              '--disable-dev-shm-usage',
              '--disable-extensions',
              '--mute-audio',
              '--js-flags=--max-old-space-size=512',
            ],
    },
  },
  projects: [
    {
      name: 'chromium',
      use: { browserName: 'chromium' as const },
    },
  ],
};

export default config;
