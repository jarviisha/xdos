import { expect, test } from '@playwright/test'

// The console on a phone: the page does not scroll sideways, and the
// configuration's summary shows the connection on the first screen rather
// than a wall of passed checks.

test('the source summary fits a phone and leads with the connection', async ({ page }) => {
  await page.goto('/console/source')
  await expect(page.getByRole('heading', { name: 'Kết nối' })).toBeVisible()

  const width = await page.evaluate(() => document.documentElement.scrollWidth)
  expect(width).toBeLessThanOrEqual(375)

  await expect(page.getByText(/Mọi kiểm tra đều đạt|kiểm tra đạt/).first()).toBeVisible()
  const connection = await page.getByRole('heading', { name: 'Kết nối' }).boundingBox()
  expect(connection?.y ?? 9999).toBeLessThan(812)
})

test('the overview and the yaml editor fit a phone', async ({ page }) => {
  for (const path of ['/console/', '/console/source?tab=yaml', '/console/map']) {
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    const width = await page.evaluate(() => document.documentElement.scrollWidth)
    expect(width, path).toBeLessThanOrEqual(375)
  }
})
