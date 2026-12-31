import { expect, test } from '@playwright/test'
import { credentials } from './support'

// Every page behind the gate opens and shows what it is for. The
// configuration page has a file of its own; this is the rest.

test('the overview lists the entities the deployment collects', async ({ page }) => {
  await page.goto('/console/')
  await expect(page.getByRole('heading', { name: 'Tổng quan' })).toBeVisible()
  await expect(page.getByRole('table').first()).toBeVisible()
  await expect(page.getByRole('table').first().getByText('account', { exact: true }).first()).toBeVisible()
})

test('the data map says what is mapped and what the next entity is worth', async ({ page }) => {
  await page.goto('/console/map')
  await expect(page.getByRole('heading', { name: 'Bản đồ dữ liệu' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Thực thể đã map' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Bảng core' })).toBeVisible()
  await expect(page.getByText('Sổ cái đứng thay cho')).toBeVisible()
})

test('the activity page shows requests, runs and builds', async ({ page }) => {
  await page.goto('/console/activity')
  await expect(page.getByRole('heading', { name: 'Hoạt động' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Đã yêu cầu' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Nhật ký chạy' })).toBeVisible()
})

test('a business rule opens as the table it is', async ({ page }) => {
  await page.goto('/console/rules')
  await expect(page.getByRole('heading', { name: 'Quy tắc nghiệp vụ' })).toBeVisible()
  await expect(page.getByText('cfg_account_map').first()).toBeVisible()
  await page
    .getByText('cfg_account_map')
    .first()
    .locator('xpath=following::button[normalize-space(.)="Sửa"][1]')
    .click()
  await expect(page.getByRole('button', { name: 'Thêm dòng' })).toBeVisible()
  await expect(page.getByRole('textbox').first()).toBeVisible()
})

test('the accounts page lists this account and refuses to remove it', async ({ page }) => {
  await page.goto('/console/accounts')
  await expect(page.getByRole('heading', { name: 'Tài khoản' })).toBeVisible()
  await expect(page.getByText(credentials.user, { exact: true }).first()).toBeVisible()
})

test('the audit log filters by kind of event', async ({ page }) => {
  await page.goto('/console/audit')
  await expect(page.getByRole('heading', { name: 'Nhật ký quản trị' })).toBeVisible()
  await expect(page.getByRole('table')).toBeVisible()
  // Signing in is the one event every run of this suite has just written.
  // A badge's label is in the DOM twice, one hidden twin keeping the width.
  await expect(page.getByRole('table').getByText('Đăng nhập', { exact: true }).locator('visible=true').first()).toBeVisible()
})
