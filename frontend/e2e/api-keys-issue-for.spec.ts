import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi } from './mock'

// #868: the "Issue for" box on Admin > API Keys is a search with a list under
// it. The server is mocked here (what is checked is the box's behaviour, its
// keyboard use and its announcements); who may own a key is the server's rule,
// tested against Postgres.

const SAM = {
  id: 'u-sam', email: 'sam.staff@example.com', display_name: 'Sam Staff', role: 'staff', disabled: false,
  auth_type: 'local', has_password: true, mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}
const HESK = {
  id: 'u-hesk', email: 'hesk.admin@example.com', display_name: 'Hesk Admin', role: 'admin', disabled: false,
  auth_type: 'local', has_password: true, mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}
const SCOPES = [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }]
const NOBODY_REASON =
  'Only staff members can have a key issued for them here. Administrators can make their own key, and requesters and service accounts cannot have keys.'

// The user list answers by text and by the role the picker asks for, as the
// server does: staff for the choosable rows, administrators greyed.
async function openAPIKeys(page: Page) {
  await mockAdminApi(page, { short: true })
  await page.route(
    (url) => url.pathname === '/api/v1/admin/users',
    (route) => {
      const params = new URL(route.request().url()).searchParams
      const q = (params.get('q') ?? '').toLowerCase()
      const role = params.get('role')
      const hits = [SAM, HESK]
        .filter((u) => !role || u.role === role)
        .filter((u) => `${u.display_name} ${u.email}`.toLowerCase().includes(q))
      return route.fulfill({ json: hits, headers: { 'X-Total-Count': String(hits.length) } })
    },
  )
  await page.route(
    (url) => url.pathname === '/api/v1/admin/scopes',
    (route) => route.fulfill({ json: SCOPES }),
  )
  await page.goto('/admin/api-keys')
  // The form sits behind the header's Add button (#871): open it as a person does.
  await page.getByRole('button', { name: 'Add new key' }).first().click()
  return page.getByRole('combobox', { name: /issue for/i })
}

test.describe('API Keys: Issue for search', () => {
  test.use({ viewport: { width: 1280, height: 900 } })

  test('a search that matches nobody says so, and why', async ({ page }) => {
    const box = await openAPIKeys(page)
    await box.fill('zzqq')
    await expect(page.getByText('No staff account matches "zzqq".')).toBeVisible()
    await expect(page.getByText(NOBODY_REASON)).toBeVisible()
    await expect(page.getByRole('status')).toHaveText('No matches')
  })

  test('an administrator is listed greyed, with the reason, and cannot be chosen', async ({ page }) => {
    const box = await openAPIKeys(page)
    await box.fill('hesk')
    const row = page.getByRole('option', { name: /Hesk Admin/ })
    await expect(row).toBeVisible()
    await expect(row).toHaveAttribute('aria-disabled', 'true')
    await expect(row).toContainText('Administrator: a key can be issued only for a staff member or yourself')

    // Forced: Playwright will not click an aria-disabled element at all, and the
    // point here is that a real click on the greyed row chooses nothing.
    await row.click({ force: true })
    // Still the search: nothing was chosen, so the Change line is not shown.
    await expect(box).toBeVisible()
    await expect(page.getByRole('button', { name: 'Change' })).toHaveCount(0)
  })

  test('keyboard only: Down to the staff member, Enter chooses them', async ({ page }) => {
    const box = await openAPIKeys(page)
    await box.focus()
    await page.keyboard.type('sam')
    const sam = page.getByRole('option', { name: /Sam Staff/ })
    await expect(sam).toBeVisible()
    await page.keyboard.press('ArrowDown')
    await expect(box).toHaveAttribute('aria-activedescendant', (await sam.getAttribute('id')) ?? 'missing')
    await page.keyboard.press('Enter')
    await expect(page.getByText('Issue for')).toBeVisible()
    await expect(page.getByText('Sam Staff (sam.staff@example.com, staff)')).toBeVisible()
    await expect(page.getByRole('combobox', { name: /issue for/i })).toHaveCount(0)
  })

  test('the box and its list pass axe', async ({ page }) => {
    const box = await openAPIKeys(page)
    await box.fill('hesk')
    await expect(page.getByRole('option', { name: /Hesk Admin/ })).toBeVisible()

    const { violations } = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa'])
      .analyze()
    expect(violations.map((v) => `${v.id}: ${v.help}`)).toEqual([])
  })
})
