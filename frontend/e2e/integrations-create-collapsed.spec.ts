import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Locator, type Page } from '@playwright/test'
import { mockAdminApi } from './mock'

// #871: the three Integrations tabs (API Keys, OAuth Clients, Webhooks) open on
// their list. The create form is behind the header's Add button: the button
// opens it in place with focus on its first field, Escape closes it, and a
// touch screen gets a 44px target. The server is mocked; what is checked is the
// page's behaviour, its layout and its accessibility.

const SCOPES = [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }]
const KEY = {
  id: 'k-1', name: 'Hermes', user_id: 'u-ada', created_by: 'u-ada', owner_name: 'Ada Lovelace',
  owner_email: 'ada@example.com', scopes: ['tickets:read'], created_at: '2026-09-20T10:05:00Z', beyond_limit: false,
}
const CLIENT = {
  id: 'c-1', name: 'JIRA sync', client_id: 'cid-jira', scopes: ['tickets:read'], user_id: 'u-svc',
  groups: [], created_at: '2026-09-20T10:05:00Z', last_used_at: '2026-09-21T08:00:00Z',
}
const HOOK = {
  id: 'wh-1', url: 'https://example.com/hooks/helpdesk', url_masked: 'https://example.com/…',
  events: ['ticket.created'], enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'slack',
  last_delivery: null,
}

type Tab = {
  name: string
  path: string
  api: string
  list: unknown[]
  listed: string
  add: string
  field: (page: Page) => Locator
}

const TABS: Tab[] = [
  {
    name: 'API Keys', path: '/admin/api-keys', api: '/admin/api-keys', list: [KEY], listed: 'Hermes',
    add: 'Add new key', field: (page) => page.getByPlaceholder(/key name/i),
  },
  {
    name: 'OAuth Clients', path: '/admin/oauth-clients', api: '/admin/oauth-clients', list: [CLIENT], listed: 'JIRA sync',
    add: 'Add new OAuth client', field: (page) => page.getByPlaceholder(/client name/i),
  },
  {
    name: 'Webhooks', path: '/admin/webhooks', api: '/admin/webhooks', list: [HOOK], listed: 'https://example.com/hooks/helpdesk',
    add: 'Add new webhook', field: (page) => page.getByLabel('Webhook URL'),
  },
]

async function openTab(page: Page, tab: Tab) {
  await mockAdminApi(page, { short: true })
  await page.route('**/api/v1/admin/scopes**', (route) => route.fulfill({ json: SCOPES }))
  await page.route(`**/api/v1${tab.api}`, (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: tab.list }) : route.fallback())
  await page.goto(tab.path)
  await expect(page.getByRole('heading', { level: 1, name: tab.name })).toBeVisible()
  await expect(page.getByText(tab.listed).first()).toBeVisible()
}

for (const tab of TABS) {
  test.describe(tab.name, () => {
    test.use({ viewport: { width: 1280, height: 900 } })

    test('lists first; the form is not on the page until Add is pressed', async ({ page }) => {
      await openTab(page, tab)
      await expect(tab.field(page)).toHaveCount(0)
      const add = page.getByRole('button', { name: tab.add })
      await expect(add).toHaveAttribute('aria-expanded', 'false')
    })

    test('Add opens the form in place with focus on its first field; Escape closes it', async ({ page }) => {
      await openTab(page, tab)
      const add = page.getByRole('button', { name: tab.add })
      await add.click()
      await expect(add).toHaveAttribute('aria-expanded', 'true')
      await expect(tab.field(page)).toBeFocused()
      await expect(page.getByText(tab.listed).first()).toBeVisible()

      await page.keyboard.press('Escape')
      await expect(tab.field(page)).toHaveCount(0)
      await expect(add).toHaveAttribute('aria-expanded', 'false')
    })

    test('the list and the open form both pass axe', async ({ page }) => {
      await openTab(page, tab)
      const scan = async () => {
        const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
        return violations.map((v) => `${v.id}: ${v.help}`)
      }
      expect(await scan()).toEqual([])
      await page.getByRole('button', { name: tab.add }).click()
      await expect(tab.field(page)).toBeFocused()
      expect(await scan()).toEqual([])
    })
  })

  test.describe(`${tab.name} on a touch screen`, () => {
    test.use({ hasTouch: true, viewport: { width: 375, height: 812 } })

    test('Add is at least 44px high and inside the screen', async ({ page }) => {
      await openTab(page, tab)
      const box = await page.getByRole('button', { name: tab.add }).boundingBox()
      expect(box, 'Add has a box').not.toBeNull()
      expect(box!.height, 'Add height').toBeGreaterThanOrEqual(44)
      expect(box!.x + box!.width, 'Add inside the screen').toBeLessThanOrEqual(375)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
    })
  })
}
