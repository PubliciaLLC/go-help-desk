import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Locator, type Page } from '@playwright/test'
import { mockAdminApi, mockApi, ME_ADMIN } from './mock'

// #871: the create forms of the Integrations tabs (API Keys, OAuth Clients,
// Webhooks), of Groups and Canned Responses, and of Your account (My API keys)
// sit behind an Add button. The list comes first; the button opens the form in
// place with focus on its first field; Cancel and Escape close it and return
// focus to the button. A touch screen gets 44px targets, and the open form fits
// a phone. The server is mocked: what is checked is the page's behaviour, its
// layout and its accessibility.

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
const GROUP = { id: 'g-1', name: 'Tier 1 team', description: '', active: true }
const RESPONSE = { id: 'r-1', name: 'Greeting reply', body: 'Hello there', sort_order: 0 }
const MY_KEY = {
  id: 'mk-1', name: 'laptop script', user_id: 'u-admin', created_by: 'u-admin', scopes: ['tickets:read'],
  created_at: '2026-09-20T10:05:00Z',
}
const ACCOUNT_ME = { ...ME_ADMIN, can_create_api_keys: true, api_key_max_lifetime_years: -1 }

type Tab = {
  name: string
  path: string
  // The page's header Add button, and the heading of its region (the account
  // page holds this section among others).
  add: string
  root?: string
  // The list's visible text, so the test knows the list has loaded.
  listed: string
  field: (page: Page) => Locator
  // The form's submit button, by its name.
  submit: string
  mock: (page: Page) => Promise<void>
}

async function listOf(page: Page, api: string, json: unknown) {
  await page.route(`**/api/v1${api}`, (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json }) : route.fallback())
}

const TABS: Tab[] = [
  {
    name: 'API Keys', path: '/admin/api-keys', add: 'Add new key', listed: 'Hermes', submit: 'Create',
    field: (page) => page.getByPlaceholder(/key name/i),
    mock: async (page) => {
      await mockAdminApi(page, { short: true })
      await listOf(page, '/admin/api-keys', [KEY])
      await page.route('**/api/v1/admin/scopes**', (route) => route.fulfill({ json: SCOPES }))
    },
  },
  {
    name: 'OAuth Clients', path: '/admin/oauth-clients', add: 'Add new OAuth client', listed: 'JIRA sync', submit: 'Create',
    field: (page) => page.getByPlaceholder(/client name/i),
    mock: async (page) => {
      await mockAdminApi(page, { short: true })
      await listOf(page, '/admin/oauth-clients', [CLIENT])
      await page.route('**/api/v1/admin/scopes**', (route) => route.fulfill({ json: SCOPES }))
    },
  },
  {
    name: 'Webhooks', path: '/admin/webhooks', add: 'Add new webhook', listed: 'https://example.com/hooks/helpdesk', submit: 'Create',
    field: (page) => page.getByLabel('Webhook URL'),
    mock: async (page) => {
      await mockAdminApi(page, { short: true })
      await listOf(page, '/admin/webhooks', [HOOK])
    },
  },
  {
    name: 'Groups', path: '/admin/groups', add: 'Add new group', listed: 'Tier 1 team', submit: 'Create group',
    field: (page) => page.getByPlaceholder(/tier 1 support/i),
    mock: async (page) => {
      await mockAdminApi(page, { short: true })
      await listOf(page, '/admin/groups', [GROUP])
    },
  },
  {
    name: 'Canned Responses', path: '/admin/canned-responses', add: 'Add new canned response', listed: 'Greeting reply',
    submit: 'Add',
    field: (page) => page.getByPlaceholder(/password reset/i),
    mock: async (page) => {
      await mockAdminApi(page, { short: true })
      await listOf(page, '/admin/canned-responses', [RESPONSE])
    },
  },
  {
    name: 'Your account (My API keys)', path: '/account', add: 'Add new key', root: '#api-keys',
    listed: 'laptop script', submit: 'Create key',
    field: (page) => page.getByPlaceholder(/key name/i),
    mock: async (page) => {
      await mockApi(page, { me: ACCOUNT_ME })
      await page.route('**/api/v1/me', (route) =>
        route.request().method() === 'GET' ? route.fulfill({ json: ACCOUNT_ME }) : route.fallback())
      await listOf(page, '/me/api-keys', [MY_KEY])
      await page.route('**/api/v1/me/api-keys/scopes', (route) => route.fulfill({ json: SCOPES }))
    },
  },
]

// The region the page's header Add button lives in.
function region(page: Page, tab: Tab) {
  return tab.root ? page.locator(tab.root) : page.locator('main')
}

// The header button is the one that controls the form (aria-controls). Found by
// that, not by its label, which reads Cancel while the form is open.
function addButton(page: Page, tab: Tab) {
  const label = tab.add.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return region(page, tab)
    .locator('button[aria-controls]')
    .filter({ hasText: new RegExp(`^\\s*(${label}|Cancel)\\s*$`) })
    .first()
}

async function openTab(page: Page, tab: Tab) {
  await tab.mock(page)
  await page.goto(tab.path)
  if (!tab.root) await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible()
  await expect(region(page, tab).getByText(tab.listed).first()).toBeVisible()
}

async function scan(page: Page) {
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  return violations.map((v) => `${v.id}: ${v.help}`)
}

for (const tab of TABS) {
  test.describe(tab.name, () => {
    test.use({ viewport: { width: 1280, height: 900 } })

    test('lists first; the form is not on the page until Add is pressed', async ({ page }) => {
      await openTab(page, tab)
      await expect(tab.field(page)).toHaveCount(0)
      await expect(addButton(page, tab)).toHaveAttribute('aria-expanded', 'false')
    })

    test('Add opens the form in place with focus on its first field, and reads Cancel', async ({ page }) => {
      await openTab(page, tab)
      const add = addButton(page, tab)
      await add.click()
      await expect(add).toHaveAttribute('aria-expanded', 'true')
      await expect(add).toHaveText('Cancel')
      await expect(tab.field(page)).toBeFocused()
      await expect(region(page, tab).getByText(tab.listed).first()).toBeVisible()
      // One Add button on screen at a time: none while the form is open.
      await expect(region(page, tab).getByRole('button', { name: tab.add })).toHaveCount(0)
    })

    test('Escape on a pristine form closes it and returns focus to the Add button', async ({ page }) => {
      await openTab(page, tab)
      const add = addButton(page, tab)
      await add.click()
      await expect(tab.field(page)).toBeFocused()
      await page.keyboard.press('Escape')
      await expect(tab.field(page)).toHaveCount(0)
      await expect(add).toBeFocused()
      await expect(add).toHaveAttribute('aria-expanded', 'false')
    })

    test('the list and the open form both pass axe', async ({ page }) => {
      await openTab(page, tab)
      expect(await scan(page)).toEqual([])
      await addButton(page, tab).click()
      await expect(tab.field(page)).toBeFocused()
      expect(await scan(page)).toEqual([])
    })
  })

  test.describe(`${tab.name} on a phone`, () => {
    test.use({ hasTouch: true, viewport: { width: 375, height: 812 } })

    test('Add is at least 44px high and inside the screen; the open form has 44px Create and Cancel and fits', async ({ page }) => {
      await openTab(page, tab)
      const add = addButton(page, tab)
      const box = await add.boundingBox()
      expect(box, 'Add has a box').not.toBeNull()
      expect(box!.height, 'Add height').toBeGreaterThanOrEqual(44)
      expect(box!.x + box!.width, 'Add inside the screen').toBeLessThanOrEqual(375)

      await add.click()
      await expect(tab.field(page)).toBeFocused()
      const submit = region(page, tab).getByRole('button', { name: tab.submit, exact: true })
      const cancel = region(page, tab).getByRole('button', { name: 'Cancel', exact: true }).last()
      for (const [label, target] of [['Create', submit], ['Cancel', cancel]] as const) {
        const b = await target.boundingBox()
        expect(b, `${label} has a box`).not.toBeNull()
        expect(b!.height, `${label} height`).toBeGreaterThanOrEqual(44)
        expect(b!.x + b!.width, `${label} inside the screen`).toBeLessThanOrEqual(375)
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
    })
  })
}

// Pressing Cancel on the form itself (not the header), with the form pristine,
// also returns focus to the Add button.
test.describe('Groups: the form\'s own Cancel', () => {
  test.use({ viewport: { width: 1280, height: 900 } })

  test('closes the form and returns focus to the header button', async ({ page }) => {
    const tab = TABS.find((t) => t.name === 'Groups')!
    await openTab(page, tab)
    const add = addButton(page, tab)
    await add.click()
    await expect(tab.field(page)).toBeFocused()
    await page.getByRole('button', { name: 'Cancel', exact: true }).last().click()
    await expect(tab.field(page)).toHaveCount(0)
    await expect(add).toBeFocused()
  })
})
