import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page, type Route } from '@playwright/test'
import { mockApi, ME_ADMIN } from './mock'

// #877: Admin, People, Users hides disabled accounts until "Show disabled users"
// is turned on. The server is mocked here, and filters the way it does (q, role,
// disabled, paging, X-Total-Count); the rules are checked against Postgres by
// the Go tests. What is checked here is what the page shows and how it is used:
// the default, the switch, the hint, the keyboard, the 44px touch target and axe.

const ACCOUNT = { auth_type: 'local', mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' }
const ANN = { ...ACCOUNT, id: 'u-ann', display_name: 'Ann Enabled', email: 'ann@example.com', role: 'staff', disabled: false }
const BEA = { ...ACCOUNT, id: 'u-bea', display_name: 'Bea Gone', email: 'bea@example.com', role: 'staff', disabled: true }
const DIRECTORY = [ANN, BEA]

// The list as the server answers GET /admin/users in paged mode.
async function mockDirectory(page: Page) {
  await mockApi(page, { me: ME_ADMIN })
  await page.route('**/api/v1/admin/users**', async (route: Route) => {
    const url = new URL(route.request().url())
    const q = (url.searchParams.get('q') ?? '').toLowerCase()
    const role = url.searchParams.get('role')
    const disabled = url.searchParams.get('disabled')
    const rows = DIRECTORY.filter((u) => {
      if (q && !`${u.display_name} ${u.email}`.toLowerCase().includes(q)) return false
      if (role && u.role !== role) return false
      if (disabled === 'false' && u.disabled) return false
      if (disabled === 'true' && !u.disabled) return false
      return true
    })
    const perPage = Number(url.searchParams.get('per_page') ?? 50)
    const from = (Number(url.searchParams.get('page') ?? 1) - 1) * perPage
    await route.fulfill({ json: rows.slice(from, from + perPage), headers: { 'X-Total-Count': String(rows.length) } })
  })
}

function toggle(page: Page) {
  return page.getByRole('checkbox', { name: 'Show disabled users' })
}

test.describe('the People list hides disabled accounts by default', () => {
  test.beforeEach(async ({ page }) => {
    await mockDirectory(page)
  })

  test('the switch is off, and disabled accounts are not listed', async ({ page }) => {
    await page.goto('/admin/users')
    await expect(page.getByRole('cell', { name: 'Ann Enabled' })).toBeVisible()
    await expect(toggle(page)).not.toBeChecked()
    await expect(page.getByRole('cell', { name: 'Bea Gone' })).toHaveCount(0)
  })

  test('turning it on lists the disabled account with its badge', async ({ page }) => {
    await page.goto('/admin/users')
    await toggle(page).check()
    const bea = page.getByRole('row', { name: /Bea Gone/ })
    await expect(bea).toBeVisible()
    await expect(bea.getByText('Disabled', { exact: true })).toBeVisible()
    await expect(page.getByText('Showing 1-2 of 2')).toBeVisible()
  })

  test('a search that matches only a disabled account says so, and the switch shows it', async ({ page }) => {
    await page.goto('/admin/users')
    await page.getByRole('searchbox', { name: 'Search users' }).fill('bea')
    await page.getByRole('button', { name: 'Search', exact: true }).click()
    await expect(page.getByText('1 disabled account matches. Turn on Show disabled users.')).toBeVisible()

    await toggle(page).check()
    await expect(page.getByRole('cell', { name: 'Bea Gone' })).toBeVisible()
    await expect(page.getByText('disabled account matches')).toHaveCount(0)
  })

  test('the switch is reached and operated from the keyboard', async ({ page }) => {
    await page.goto('/admin/users')
    await expect(page.getByRole('cell', { name: 'Ann Enabled' })).toBeVisible()
    await toggle(page).focus()
    await page.keyboard.press('Space')
    await expect(toggle(page)).toBeChecked()
    await expect(page.getByRole('cell', { name: 'Bea Gone' })).toBeVisible()
  })

  test('the page is axe clean with the switch off and on', async ({ page }) => {
    await page.goto('/admin/users')
    await expect(page.getByRole('cell', { name: 'Ann Enabled' })).toBeVisible()
    for (const on of [false, true]) {
      if (on) await toggle(page).check()
      const { violations } = await new AxeBuilder({ page })
        .include('main')
        .withTags(['wcag2a', 'wcag2aa'])
        .analyze()
      expect(violations.map((v) => `${v.id}: ${v.help}`), `switch ${on ? 'on' : 'off'}`).toEqual([])
    }
  })
})

test.describe('the switch on a touch screen', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('its label is at least 44px tall and the page does not scroll sideways', async ({ page }) => {
    await mockDirectory(page)
    await page.goto('/admin/users')
    await expect(page.getByRole('cell', { name: 'Ann Enabled' })).toBeVisible()
    expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true)

    const label = toggle(page).locator('xpath=..')
    const box = (await label.boundingBox())!
    expect(box.height, await label.innerHTML()).toBeGreaterThanOrEqual(44)

    const m = await page.evaluate(() => {
      const main = document.querySelector('main')!
      return { sw: main.scrollWidth, cw: main.clientWidth, dw: document.documentElement.scrollWidth }
    })
    expect(m.sw, 'main is wider than its own box').toBeLessThanOrEqual(m.cw)
    expect(m.dw, 'the document is wider than 390px').toBeLessThanOrEqual(390)
  })
})
