import { expect, test } from '@playwright/test'
import { alerts, api, tab, textarea } from './support'

// The draft: what the page holds between an edit and a save, and how it is
// protected — from a broken save, from a lost draft, from another
// administrator's save. A draft is the page's own state, so every test
// starts without one: nothing has to be discarded after.

test('a broken yaml names its line, marks the box and holds the save', async ({ page }) => {
  await page.goto('/console/source?tab=yaml')
  const box = textarea(page)
  const original = await box.inputValue()
  await box.fill('source: [\n' + original)

  await expect(page.getByText(/Lỗi cú pháp YAML ở dòng \d+/)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Lưu bản mới' })).toBeDisabled()
  await expect(box).toHaveAttribute('aria-invalid', 'true')

  await page.getByRole('button', { name: /^Tới dòng \d+$/ }).first().click()
  await expect(box).toBeFocused()
  const selection = await box.evaluate((el: HTMLTextAreaElement) => el.selectionEnd - el.selectionStart)
  expect(selection).toBeGreaterThan(0)
})

test('a draft survives a change of tab and asks before the page is left', async ({ page }) => {
  await page.goto('/console/source?tab=yaml')
  const box = textarea(page)
  await box.fill((await box.inputValue()) + '\n# e2e draft')

  await tab(page, 'Tóm tắt').click()
  await expect(page.getByRole('alertdialog')).toHaveCount(0)
  await tab(page, 'YAML').click()
  await expect(box).toHaveValue(/# e2e draft/)

  await page.getByRole('link', { name: 'Bản đồ dữ liệu' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'Ở lại' }).click()
  await expect(page).toHaveURL(/\/console\/source/)
  await expect(box).toHaveValue(/# e2e draft/)

  await page.getByRole('link', { name: 'Bản đồ dữ liệu' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Bỏ sửa và rời' }).click()
  await expect(page).toHaveURL(/\/console\/map/)
})

// The other half of the draft: what is typed into a form and has not reached
// the draft yet. It lives in the form, so a change of tab is what loses it.
test('what a form holds unapplied is asked about before it is lost', async ({ page }) => {
  await page.goto('/console/source')
  await page.getByRole('button', { name: 'Sửa kết nối' }).click()
  const rate = page.getByLabel('Giới hạn nhịp')
  const running = await rate.inputValue()
  const typed = running === '9/s' ? '8/s' : '9/s'
  await rate.fill(typed)

  // A change of tab asks, and saying no keeps the form as it was.
  page.once('dialog', (dialog) => void dialog.dismiss())
  await tab(page, 'YAML').click()
  await expect(page.getByRole('heading', { name: 'Kết nối và xác thực' })).toBeVisible()
  await expect(page.getByLabel('Giới hạn nhịp')).toHaveValue(typed)

  // Leaving the page asks with the dialog the draft uses, and says what it
  // is about, although the YAML has not changed.
  await page.getByRole('link', { name: 'Bản đồ dữ liệu' }).click()
  const leaving = page.getByRole('alertdialog')
  await expect(leaving).toContainText('chưa được áp vào bản nháp')
  await leaving.getByRole('button', { name: 'Ở lại' }).click()
  await expect(page).toHaveURL(/\/console\/source/)
  await expect(page.getByLabel('Giới hạn nhịp')).toHaveValue(typed)

  // Saying yes is what discards it, and nothing reached the draft.
  page.once('dialog', (dialog) => void dialog.accept())
  await tab(page, 'YAML').click()
  await expect(page).toHaveURL(/tab=yaml/)
  await expect(page.getByText('Không khác bản đang chạy')).toBeVisible()
  await tab(page, 'Tóm tắt').click()
  await page.getByRole('button', { name: 'Sửa kết nối' }).click()
  await expect(page.getByLabel('Giới hạn nhịp')).toHaveValue(running)
})

test('writing a secret keeps the draft', async ({ page }) => {
  await page.goto('/console/source?tab=yaml')
  const box = textarea(page)
  await box.fill((await box.inputValue()) + '\n# e2e draft')

  await tab(page, 'Bí mật').click()
  await page.getByLabel('Tên biến').fill('XDOS_E2E_TMP')
  await page.getByLabel('Giá trị mới').last().fill('tmp-value')
  await page.getByLabel('Giá trị mới').last().locator('xpath=following::button[normalize-space(.)="Lưu"][1]').click()
  const written = page.locator('code', { hasText: 'XDOS_E2E_TMP' })
  await expect(written).toBeVisible()
  await written.first().locator('xpath=following::button[normalize-space(.)="Xoá"][1]').click()
  await expect(written).toHaveCount(0)

  await tab(page, 'YAML').click()
  await expect(box).toHaveValue(/# e2e draft/)
})

test('a save over a version somebody else replaced is refused and can be reconciled', async ({ page }) => {
  test.skip(!process.env.E2E_WRITES, 'saves configuration versions; run with E2E_WRITES=1')
  await page.goto('/console/source?tab=yaml')
  const box = textarea(page)
  const current = (await api<{ version: number; body: string }>(page, '/api/console/source')).body
  await box.fill(current.body + '\n# e2e conflict')

  // Somebody else saves first, through the api, from this same session.
  const other = await api<{ version: number }>(page, '/api/console/source', {
    method: 'PUT',
    body: { body: current.body, note: 'e2e: somebody else saved', baseVersion: current.version },
  })
  expect(other.status).toBe(200)

  await page.getByRole('button', { name: 'Lưu bản mới' }).click()
  await expect(page.getByText(/Người khác đã lưu một bản mới/)).toBeVisible()
  await page.getByRole('button', { name: 'Tải bản mới nhất, giữ bản sửa' }).click()
  await expect(box).toHaveValue(/# e2e conflict/)
  await expect(page.getByText(new RegExp(`Bản đã lưu #${other.body.version}`)).first()).toBeVisible()

  await page.getByRole('button', { name: 'Lưu bản mới' }).click()
  await expect(page.getByText(/Đã lưu bản #\d+/)).toBeVisible({ timeout: 15_000 })

  // Back to the text the deployment ran on, so the suite leaves the
  // configuration as it found it, one version further along.
  const now = (await api<{ version: number }>(page, '/api/console/source')).body
  const back = await api(page, '/api/console/source', {
    method: 'PUT',
    body: { body: current.body, note: `e2e: back to the text of #${current.version}`, baseVersion: now.version },
  })
  expect(back.status, await alerts(page)).toBe(200)
  await page.reload()
})
