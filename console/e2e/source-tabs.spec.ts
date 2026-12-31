import { expect, test } from '@playwright/test'
import { tab } from './support'

// The configuration page's tabs, each reachable by url, each reading the
// deployment's own data.

test('a tab and an entity can be opened from the url', async ({ page }) => {
  await page.goto('/console/source?tab=secrets')
  await expect(page.getByRole('heading', { name: 'Bí mật' })).toBeVisible()

  await page.goto('/console/source?tab=stored&entity=account')
  await expect(page.getByText(/Đọc trên: /)).toBeVisible()
  await expect(page.getByText(/đối chiếu trên \d+/)).toBeVisible()

  await tab(page, 'YAML').click()
  await expect(page).toHaveURL(/tab=yaml/)
})

test('the stored records read the mapping with the stored key', async ({ page }) => {
  await page.goto('/console/source?tab=stored&entity=account')
  // A column mapped from $id reads as present in every record: the key
  // travels with the payload, as it does in a dry run.
  await expect(page.getByText('Mọi cột khai báo đều đọc được giá trị')).toBeVisible()
  const idRow = page.locator('tr', { hasText: '$id' }).first()
  await expect(idRow).toBeVisible()
  await expect(idRow).not.toContainText('cột có đường dẫn không tồn tại')
})

test('an entity with nothing collected offers the two ways forward', async ({ page }) => {
  await page.goto('/console/source?tab=stored&entity=customer')
  const empty = page.getByText('Chưa thu bản ghi nào cho thực thể này')
  const none = await empty.waitFor({ timeout: 8_000 }).then(() => true, () => false)
  test.skip(!none, 'this deployment has collected customers')
  await page.getByRole('button', { name: 'Chạy thử thực thể này' }).click()
  await expect(page).toHaveURL(/tab=dryRun&entity=customer/)
  await expect(page.getByRole('heading', { name: 'Chạy thử' })).toBeVisible()
})

test('the secrets tab says where each value comes from', async ({ page }) => {
  await page.goto('/console/source?tab=secrets')
  await expect(page.getByRole('heading', { name: 'Bí mật' })).toBeVisible()
  // Every name the configuration asks for is listed with a status badge.
  const names = page.locator('code')
  expect(await names.count()).toBeGreaterThan(0)
  await expect(page.getByText(/đã lưu|có trong \.env|chưa có/).first()).toBeVisible()
})

test("the deployment's own sql opens its form under the button, name focused", async ({ page }) => {
  await page.goto('/console/source?tab=models')
  await expect(page.getByRole('heading', { name: 'SQL của triển khai' })).toBeVisible()
  await page.getByRole('button', { name: 'Thêm mô hình' }).click()
  await expect(page.getByRole('heading', { name: 'Mô hình mới' })).toBeVisible()
  await expect(page.getByLabel('Tên file')).toBeFocused()
  const form = await page.getByRole('heading', { name: 'Mô hình mới' }).boundingBox()
  const firstFile = await page.locator('code', { hasText: /\.sql$/ }).first().boundingBox()
  if (form && firstFile) expect(form.y).toBeLessThan(firstFile.y)
  await page.getByRole('button', { name: 'Huỷ' }).click()
})

test('the history lists the saved versions', async ({ page }) => {
  await page.goto('/console/source?tab=history')
  await expect(page.getByRole('button', { name: /^Lịch sử \(\d+\)/ }).first()).toBeVisible()
})
