import { expect, test } from '@playwright/test'
import { credentials, signIn } from './support'

// The door: a wrong password is refused where it was typed, a right one
// lands on the overview, and signing out leads back here.
test.use({ storageState: { cookies: [], origins: [] } })

test('a wrong password is refused on the login page', async ({ page }) => {
  await signIn(page, credentials.user, 'not-the-password')
  await expect(page.getByRole('alert')).toContainText('Sai tài khoản hoặc mật khẩu')
  await expect(page).toHaveURL(/\/console\/login$/)
})

test('an unsigned request is sent to the login page', async ({ page }) => {
  await page.goto('/console/source')
  await expect(page).toHaveURL(/\/console\/login/)
})

test('signing in opens the overview and signing out closes it', async ({ page }) => {
  await signIn(page)
  await expect(page).toHaveURL(/\/console\/?$/)
  await expect(page.getByRole('heading', { name: 'Tổng quan' })).toBeVisible()
  await expect(page.getByText(credentials.user, { exact: true })).toBeVisible()
  // The page and the api agree on the console contract.
  await expect(page.getByText('Bản console này cũ hơn máy chủ')).toHaveCount(0)

  await page.getByRole('button', { name: 'Đăng xuất' }).click()
  await expect(page).toHaveURL(/\/console\/login/)
  await page.goto('/console/')
  await expect(page).toHaveURL(/\/console\/login/)
})
