import { expect, test } from '@playwright/test'
import { applyButton, diffBadges, tab, textarea } from './support'

// The forms on the summary tab, each writing only the keys it owns into
// the draft: the change shows in the yaml tab's diff and nowhere else.

test.beforeEach(async ({ page }) => {
  page.on('dialog', (d) => void d.accept())
  await page.goto('/console/source')
  await expect(page.getByRole('heading', { name: 'Kết nối' })).toBeVisible()
})

test('the connection form is prefilled and one changed key is one changed line', async ({ page }) => {
  await page.getByRole('button', { name: 'Sửa kết nối' }).click()
  await expect(page.getByLabel('Địa chỉ gốc')).toHaveValue(/\S/)
  const rate = page.getByLabel('Giới hạn nhịp')
  const before = await rate.inputValue()
  await rate.fill(before === '9/s' ? '8/s' : '9/s')
  await applyButton(page).click()
  await expect(page.getByText('Đã áp vào bản nháp')).toBeVisible()

  await tab(page, 'YAML').click()
  await expect(textarea(page)).toHaveValue(/rate_limit: [89]\/s/)
  expect(await diffBadges(page)).toBe('+1 thêm −1 bớt')
})

test('the contract list leads to an entity and then to its mapping', async ({ page }) => {
  await page.getByRole('button', { name: 'Thêm thực thể' }).click()
  await expect(page.getByRole('heading', { name: 'Thực thể của hợp đồng' })).toBeVisible()
  expect(await page.getByRole('button', { name: 'Khai báo' }).count()).toBe(20)
  expect(await page.getByText('bắt buộc', { exact: true }).count()).toBe(7)

  await page
    .getByText('supplier', { exact: true })
    .first()
    .locator('xpath=following::button[normalize-space(.)="Khai báo"][1]')
    .click()
  await expect(page.getByRole('heading', { name: 'Thực thể mới' })).toBeVisible()
  await page.getByLabel('Phần').fill('e2e')
  await page.getByLabel('Đường dẫn', { exact: true }).fill('/api/suppliers')
  await page.getByLabel('Đường dẫn tới danh sách bản ghi').fill('data')
  await page.getByLabel('Khoá bản ghi').fill('code')
  await applyButton(page).click()

  // Declared to produce a contract entity, it has nothing mapped yet, so
  // the mapping opens next and the check says so until it is filled.
  await expect(page.getByText(/Bảng staging đích: stg_supplier/)).toBeVisible()
  await page.getByLabel('Từ trường').first().fill('$id')
  await applyButton(page).click()
  await expect(page.getByText('Đã áp vào bản nháp')).toBeVisible()
  await expect(page.getByText(/problems|Lỗi cú pháp/)).toHaveCount(0)

  await tab(page, 'YAML').click()
  await expect(textarea(page)).toHaveValue(/\n {2}\w+\.e2e:\n/)
  await expect(textarea(page)).toHaveValue(/staging: supplier/)
})

test('the mapping form reads samples from the stored records and leaves an unchanged mapping alone', async ({ page }) => {
  await page.getByText('account', { exact: true }).first().click()
  await page.getByText('account', { exact: true }).first().locator('xpath=following::button[normalize-space(.)="Ánh xạ"][1]').click()
  await expect(page.getByText(/Bảng staging đích: stg_account/)).toBeVisible()
  await expect(page.getByLabel('Từ trường').first()).toHaveValue(/\S/)

  await page.getByRole('button', { name: 'Từ bản ghi đã thu' }).click()
  await expect(page.getByText(/\d+ trường trong mẫu/)).toBeVisible({ timeout: 20_000 })

  await applyButton(page).click()
  await expect(page.getByText('Đã áp vào bản nháp')).toBeVisible()
  await tab(page, 'YAML').click()
  await expect(page.getByText('Không khác bản đang chạy')).toBeVisible()
})

test('derives has a form of its own', async ({ page }) => {
  await page
    .getByRole('heading', { name: 'Sổ cái đứng thay cho' })
    .locator('xpath=following::button[normalize-space(.)="Sửa"][1]')
    .click()
  const picker = page.getByLabel('Họ bảng suy từ sổ cái')
  await picker.click()
  await page.getByRole('option', { name: /stock/ }).click()
  await page.keyboard.press('Escape')
  await applyButton(page).click()
  await expect(page.getByText('Đã áp vào bản nháp')).toBeVisible()

  await tab(page, 'YAML').click()
  await expect(textarea(page)).toHaveValue(/^derives: \[.*stock.*\]$/m)
  expect(await diffBadges(page)).toBe('+1 thêm −1 bớt')
})

test('an entity is renamed on its own line, with the cost said first', async ({ page }) => {
  await page.getByText('item', { exact: true }).first().click()
  await page.getByText('item', { exact: true }).first().locator('xpath=following::button[normalize-space(.)="Sửa"][1]').click()
  await page.getByLabel('Phần').fill('e2e')
  await expect(page.getByText(/Đổi tên thực thể: item → item\.e2e/)).toBeVisible()
  await applyButton(page).click()
  await expect(page.getByText('Đã áp vào bản nháp')).toBeVisible()

  await tab(page, 'YAML').click()
  await expect(textarea(page)).toHaveValue(/^ {2}item\.e2e:$/m)
  await expect(textarea(page)).not.toHaveValue(/^ {2}item:$/m)
  expect(await diffBadges(page)).toBe('+1 thêm −1 bớt')
})

test('nothing a form did was saved', async ({ page }) => {
  await expect(page.getByText(/Bản đã lưu #\d+/).first()).toBeVisible()
  await expect(page.getByText('Đang sửa, chưa lưu')).toHaveCount(0)
})
