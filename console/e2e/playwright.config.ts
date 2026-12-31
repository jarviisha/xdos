import { defineConfig, devices } from '@playwright/test'
import { existsSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { authState } from './support'

// The console driven in a real browser against a running deployment — the
// development stack by default. Nothing here is a unit test: every check
// signs in, clicks and reads what an operator would, and the deployment's
// own data is what is read.
//
//   E2E_BASE_URL   the site as its edge names it   (http://xdos.localhost)
//   E2E_RESOLVE    where that name resolves         (127.0.0.1:18081)
//   E2E_USER / E2E_PASSWORD   an admin account on that deployment
//   E2E_WRITES=1   also run the checks that save configuration versions
//   E2E_CHROME     a chromium binary to drive, when the one the runner
//                  wants is not installed (`npx playwright install chromium`)
//
// The name has to be the one the edge matches — a request to the port with
// no matching Host gets an empty 200 — and the session cookie is Secure, so
// a plain-http edge needs the origin treated as secure. Both are launch
// flags below, so a run needs no change to the machine.
const baseURL = process.env.E2E_BASE_URL ?? 'http://xdos.localhost'
const host = new URL(baseURL).host
const resolve = process.env.E2E_RESOLVE ?? '127.0.0.1:18081'
// The browser already on the development machine, so a run there downloads
// nothing; anywhere else the runner's own is installed and used.
const known = join(homedir(), '.cache', 'ms-playwright', 'chromium-1243', 'chrome-linux64', 'chrome')
const executablePath = process.env.E2E_CHROME ?? (existsSync(known) ? known : undefined)

export default defineConfig({
  testDir: '.',
  testMatch: '**/*.spec.ts',
  globalSetup: './setup.ts',
  // One worker: the tests share one deployment and its one draft, one
  // secrets list and one configuration history.
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 90_000,
  expect: { timeout: 10_000 },
  reporter: [['list'], ['html', { open: 'never', outputFolder: '../playwright-report' }]],
  outputDir: '../test-results',
  use: {
    baseURL,
    storageState: authState,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: {
      executablePath,
      args: ['--no-sandbox', `--host-resolver-rules=MAP ${host}:80 ${resolve}`, `--unsafely-treat-insecure-origin-as-secure=${baseURL}`],
    },
  },
  projects: [
    {
      name: 'desktop',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 1000 } },
      testIgnore: '**/mobile.spec.ts',
    },
    {
      name: 'phone',
      use: { ...devices['Pixel 5'], viewport: { width: 375, height: 812 } },
      testMatch: '**/mobile.spec.ts',
    },
  ],
})
