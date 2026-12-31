import { type Locator, type Page } from '@playwright/test'
import { fileURLToPath } from 'node:url'

// Where the signed-in session is kept between the setup and the tests,
// beside this file whatever directory the runner was started from.
export const authState = fileURLToPath(new URL('.auth/state.json', import.meta.url))

// The account the suite signs in with: an administrator on the deployment
// under test. The password is never written here.
export const credentials = {
  user: process.env.E2E_USER ?? 'e2e',
  password: process.env.E2E_PASSWORD ?? '',
}

// Signs in through the page, the way an operator does.
export async function signIn(page: Page, user = credentials.user, password = credentials.password) {
  await page.goto('/console/login')
  await page.getByLabel('Tài khoản').fill(user)
  await page.getByLabel('Mật khẩu').fill(password)
  await page.getByRole('button', { name: 'Đăng nhập' }).click()
}

// The design system's tabs are buttons whose accessible name is the label
// twice ("YAMLYAML"), not role=tab.
export function tab(page: Page, label: string): Locator {
  return page.getByRole('button', { name: new RegExp('^' + label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) }).first()
}

export function textarea(page: Page): Locator {
  return page.locator('textarea').first()
}

// Every alert on the page, joined, for a failure message that says what
// the page said.
export async function alerts(page: Page): Promise<string> {
  return (await page.locator('[role=alert]').allTextContents()).join(' | ')
}

// The yaml tab's change count, "+1 thêm −1 bớt". Each badge is in the DOM
// twice (a hidden bold twin keeps the width), so every other one is taken.
export async function diffBadges(page: Page): Promise<string> {
  const all = await page.locator('span', { hasText: /^[+−]\d+ (thêm|bớt)$/ }).allTextContents()
  return all.filter((_, i) => i % 2 === 0).join(' ')
}

// Calls the api from inside the page, with its cookie: Node's own fetch
// cannot send the Host header the edge matches on.
export async function api<T = unknown>(page: Page, path: string, init?: { method?: string; body?: unknown }): Promise<{ status: number; body: T }> {
  return page.evaluate(
    async ([p, i]) => {
      const r = await fetch(p as string, {
        method: (i as { method?: string })?.method ?? 'GET',
        headers: { 'content-type': 'application/json' },
        body: (i as { body?: unknown })?.body === undefined ? undefined : JSON.stringify((i as { body?: unknown }).body),
      })
      return { status: r.status, body: (await r.json().catch(() => null)) as T }
    },
    [path, init] as const,
  )
}

export const applyButton = (page: Page) => page.getByRole('button', { name: 'Áp vào bản nháp', exact: true })
