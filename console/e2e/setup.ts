import { chromium, type FullConfig } from '@playwright/test'
import { mkdirSync } from 'node:fs'
import { dirname } from 'node:path'
import { authState, credentials } from './support'

// Signs in once and keeps the session for every test, so the suite spends
// its time on the console rather than on the login page.
export default async function globalSetup(config: FullConfig) {
  if (!credentials.password) {
    throw new Error('E2E_PASSWORD is not set: the suite signs in as E2E_USER (default e2e), an admin on the deployment under test')
  }
  const { baseURL, launchOptions } = config.projects[0].use
  const browser = await chromium.launch(launchOptions)
  const page = await browser.newPage({ baseURL })
  await page.goto('/console/login')
  await page.getByLabel('Tài khoản').fill(credentials.user)
  await page.getByLabel('Mật khẩu').fill(credentials.password)
  await page.getByRole('button', { name: 'Đăng nhập' }).click()
  await page.waitForURL(/\/console\/?$/, { timeout: 15_000 })
  mkdirSync(dirname(authState), { recursive: true })
  await page.context().storageState({ path: authState })
  await browser.close()
}
