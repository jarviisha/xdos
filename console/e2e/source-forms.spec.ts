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

// The entities are a list beside the one being looked at: what is chosen is
// in the url, the pane follows it, and a form opens in the pane rather than
// above everything the operator was reading.
test('the entity list and the pane beside it follow one another', async ({ page }) => {
  await page.goto('/console/source?entity=account')
  await expect(page.getByRole('heading', { name: 'account', exact: true })).toBeVisible()
  await expect(page.getByText('/api/chart-of-accounts')).toBeVisible()

  await page.getByText('customer', { exact: true }).first().click()
  await expect(page).toHaveURL(/entity=customer/)
  await expect(page.getByRole('heading', { name: 'customer', exact: true })).toBeVisible()
  await expect(page.getByText('/api/Customers')).toBeVisible()

  // The form takes the pane; the list stays where it was.
  const listed = page.getByText('invoice', { exact: true }).first()
  const before = await listed.boundingBox()
  await page.getByRole('button', { name: 'Ánh xạ' }).click()
  await expect(page.getByText(/Bảng staging đích: stg_customer/)).toBeVisible()
  expect((await listed.boundingBox())?.y).toBe(before?.y)

  // And choosing another entity with something typed into the form asks
  // first. Every dialog in this file is answered yes by the hook above, so
  // what is checked here is that one was asked at all; the other answer is
  // checked where a change of tab is.
  let asked = 0
  page.on('dialog', () => {
    asked += 1
  })
  await page.getByLabel('Từ trường').first().fill('ten_DtU_e2e')
  await listed.click()
  await expect(page).toHaveURL(/entity=invoice/)
  expect(asked).toBe(1)
})

// How an entity becomes a staging table is one question, and it used to be
// answered on two tabs with a badge to say which. The pane answers it, and
// for a hand-written model the answer is read from the model itself: the
// eleven ledger entities write one table named after none of them, so a
// guess from the entity's name names a file that does not exist.
test('the pane says which table an entity builds, and opens the sql that builds it', async ({ page }) => {
  await page.goto('/console/source?entity=ledger.pk')
  const builds = page.getByText('Dựng bảng', { exact: true }).locator('xpath=..')
  await expect(builds).toContainText('stg_gl_entry')
  await expect(builds).toContainText('viết tay bằng SQL')
  // And the other ten entities that write through the same file are named,
  // because editing it from here changes what all of them produce.
  await expect(page.getByText(/Cùng dựng stg_gl_entry:.*ledger\.hd/)).toBeVisible()

  await page.getByRole('button', { name: 'Mở file SQL' }).click()
  await expect(page).toHaveURL(/tab=models&model=models%2Fstg_gl_entry\.sql/)
  await expect(page.getByText('models/stg_gl_entry.sql').first()).toBeVisible()

  // One entity can build more than one table, which is the other half of why
  // this was never a question one tab could answer: the customers are their
  // own table by declaration, and the supplier catalogue reads them too,
  // because this source keeps one list of partners.
  await page.goto('/console/source?entity=customer')
  const declared = page.getByText('Dựng bảng', { exact: true }).locator('xpath=..')
  await expect(declared).toContainText('stg_customer')
  await expect(declared).toContainText('sinh từ khai báo cột')
  await expect(declared).toContainText('stg_supplier')
  await expect(declared).toContainText('viết tay bằng SQL')
})

test('nothing a form did was saved', async ({ page }) => {
  await expect(page.getByText(/Bản đã lưu #\d+/).first()).toBeVisible()
  await expect(page.getByText('Đang sửa, chưa lưu')).toHaveCount(0)
})
