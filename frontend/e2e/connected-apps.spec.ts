import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockApi, ME_ADMIN, ME_REPORTER } from './mock'

// The connected-apps screens at 320 px, in both themes. Everything the server
// says is mocked (shapes: the /me/connections and /admin/connections answers). This is about the pages: they
// fit a phone with long names and hosts, the calls that matter go out exactly as
// intended (in particular "Disconnect everyone from this app" carries that app's id
// and the switch-off question's Yes carries none), and axe finds nothing.

test.use({ viewport: { width: 320, height: 800 }, colorScheme: 'light' })

type Theme = 'light' | 'dark'

const APP_A = '11111111-1111-4111-8111-111111111111'
const APP_B = '22222222-2222-4222-8222-222222222222'
const USER_ID = '33333333-3333-4333-8333-333333333333'
const LONG_NAME = 'Quarterly-report-assistant-'.repeat(8)
const LONG_HOST = 'a'.repeat(50) + '.' + 'b'.repeat(50) + '.example.com'
const LONG_ENTRY = 'https://' + 'c'.repeat(60) + '.example.com/' + 'p'.repeat(120) + '/'

const conn = (id: string, over: Record<string, unknown> = {}) => ({
  id,
  client_name: 'Claude',
  redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read'],
  created_at: '2026-01-02T10:00:00Z',
  expires_at: '2026-04-02T10:00:00Z',
  last_used_at: '2026-03-01T10:00:00Z',
  ...over,
})
const adminConn = (id: string, over: Record<string, unknown> = {}) => ({
  ...conn(id, over),
  app_id: APP_A,
  software_id: 'claude-desktop',
  software_version: '1.4.2',
  owner: { id: USER_ID, display_name: 'Rita Reporter', email: 'rita@example.com', role: 'user' },
  ...over,
})

const MINE = [
  conn('00000000-0000-4000-8000-000000000001'),
  conn('00000000-0000-4000-8000-000000000002', { client_name: LONG_NAME, redirect: { kind: 'web', host: LONG_HOST }, scopes: ['tickets:read', 'tickets:write'], last_used_at: null }),
  conn('00000000-0000-4000-8000-000000000003', { client_name: 'MCP Inspector', redirect: { kind: 'loopback', host: '127.0.0.1' } }),
]
const ORG = [
  adminConn('00000000-0000-4000-8000-000000000011'),
  adminConn('00000000-0000-4000-8000-000000000012', { owner: { id: 'u-2', display_name: 'Sam Staff', email: 'sam@example.com', role: 'staff' } }),
  adminConn('00000000-0000-4000-8000-000000000013', { app_id: APP_B, client_name: LONG_NAME, redirect: { kind: 'web', host: LONG_HOST } }),
]

interface Seen { method: string; url: string }

async function noHorizontalScroll(page: Page) {
  const wide = await page.evaluate(() => {
    const el = document.documentElement
    // The tab bar scrolls sideways inside itself at this width, by design.
    const wider = [...document.querySelectorAll('main *')]
      .filter((n) => !n.closest('nav[aria-label$="sections"]'))
      .filter((n) => { const r = n.getBoundingClientRect(); return r.width > 0 && r.right > window.innerWidth + 0.5 })
      .map((n) => n.tagName + '.' + String(n.className).slice(0, 50))
    return { page: el.scrollWidth - el.clientWidth, wider }
  })
  expect(wide.page, 'the page scrolls sideways at 320px').toBeLessThanOrEqual(0)
  expect(wide.wider, 'something sticks out past the 320px screen').toEqual([])
}

async function inTheme(page: Page, theme: Theme) {
  await page.addInitScript((t) => {
    try { window.localStorage.setItem('ghd.theme', t) } catch { /* follows the device: light */ }
  }, theme)
}

// The account's own page: a person with three connections.
async function mockAccount(page: Page, theme: Theme = 'light') {
  const seen: Seen[] = []
  await mockApi(page, { me: { ...ME_REPORTER, theme } })
  await page.route('**/api/v1/me/connections**', async (route) => {
    const req = route.request()
    seen.push({ method: req.method(), url: new URL(req.url()).pathname })
    if (req.method() === 'GET') return route.fulfill({ json: MINE })
    return route.fulfill({ json: { revoked: 3 } })
  })
  return seen
}

async function mockSettings(page: Page, theme: Theme = 'light', settings: Record<string, unknown> = {}) {
  const seen: Seen[] = []
  await mockApi(page, { me: { ...ME_ADMIN, theme } })
  await page.route('**/api/v1/admin/settings', async (route) => {
    const req = route.request()
    if (req.method() === 'PATCH') {
      seen.push({ method: 'PATCH', url: JSON.stringify(req.postDataJSON()) })
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({
      json: {
        post_upgrade_130_seen: true,
        mcp_connections_enabled: true,
        mcp_connection_redirect_hosts: ['https://claude.ai/api/mcp/auth_callback', LONG_ENTRY, 'chatgpt.com', 'localhost'],
        ...settings,
      },
    })
  })
  await page.route('**/api/v1/admin/settings/policy', (route) =>
    route.fulfill({ json: { step_up: ['mcp_connections_enabled', 'mcp_connection_redirect_hosts'], server_kept: [], connections_base_url: { usable: true, reason: '' } } }),
  )
  await page.route('**/api/v1/admin/connections**', async (route) => {
    const req = route.request()
    const u = new URL(req.url())
    seen.push({ method: req.method(), url: u.pathname + u.search })
    if (req.method() === 'GET') {
      return route.fulfill({ json: ORG, headers: { 'x-total-count': String(ORG.length), 'access-control-expose-headers': 'X-Total-Count' } })
    }
    return route.fulfill({ json: { revoked: 3 } })
  })
  return seen
}

async function mockUserPage(page: Page, theme: Theme = 'light') {
  const seen: Seen[] = []
  await mockApi(page, { me: { ...ME_ADMIN, theme } })
  await page.route(`**/api/v1/admin/users/${USER_ID}`, (route) =>
    route.fulfill({
      json: {
        id: USER_ID, email: 'rita@example.com', display_name: 'Rita Reporter', role: 'user', disabled: false, mfa_enabled: false,
        has_password: true, auth_type: 'local', groups: [], created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
      },
    }),
  )
  await page.route(`**/api/v1/admin/users/${USER_ID}/connections**`, async (route) => {
    const req = route.request()
    seen.push({ method: req.method(), url: new URL(req.url()).pathname })
    if (req.method() === 'GET') return route.fulfill({ json: ORG })
    return route.fulfill({ json: { revoked: 3 } })
  })
  return seen
}

test.describe('Account -> Connected apps at 320px', () => {
  test('lists the apps with long names wrapped, and Disconnect ends that one connection', async ({ page }) => {
    const seen = await mockAccount(page)
    await page.goto('/account')
    const section = page.locator('section#connected-apps')
    await expect(section.getByRole('heading', { name: 'Connected apps' })).toBeVisible()
    await expect(section.getByText('MCP Inspector')).toBeVisible()
    await expect(section.getByText('an app on this computer')).toBeVisible()
    await expect(section.getByText('http://127.0.0.1:5183/mcp')).toBeVisible()
    await expect(section.getByText(/Never paste a token, a password, a cookie or any other secret into a chat/)).toBeVisible()
    await noHorizontalScroll(page)

    await section.getByRole('button', { name: 'Disconnect MCP Inspector' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Disconnect', exact: true }).click()
    await expect.poll(() => seen.filter((s) => s.method === 'DELETE')).toEqual([
      { method: 'DELETE', url: '/api/v1/me/connections/00000000-0000-4000-8000-000000000003' },
    ])
  })

  test('Disconnect all apps asks first and sends one call with no id', async ({ page }) => {
    const seen = await mockAccount(page)
    await page.goto('/account')
    await page.getByRole('button', { name: 'Disconnect all apps' }).click()
    await expect(page.getByRole('dialog')).toContainText('all 3 apps')
    expect(seen.filter((s) => s.method === 'DELETE')).toEqual([])
    await page.getByRole('dialog').getByRole('button', { name: 'Disconnect all' }).click()
    await expect.poll(() => seen.filter((s) => s.method === 'DELETE')).toEqual([{ method: 'DELETE', url: '/api/v1/me/connections' }])
  })

  test('the box on Sign out everywhere is ticked, and says what it ends', async ({ page }) => {
    await mockAccount(page)
    let body: unknown
    await page.route('**/api/v1/me/sessions/revoke', async (route) => {
      body = route.request().postDataJSON()
      await route.fulfill({ status: 204 })
    })
    await page.goto('/account')
    await page.getByRole('button', { name: 'Sign out everywhere' }).click()
    const box = page.getByRole('dialog').getByRole('checkbox', { name: 'Also disconnect connected apps' })
    await expect(box).toBeChecked()
    await page.getByRole('dialog').getByRole('button', { name: 'Sign out everywhere' }).click()
    await expect.poll(() => body).toEqual({ disconnect_apps: true })
  })
})

test.describe('Authentication -> AI assistant connections at 320px', () => {
  test('the list and the allow-list fit on the AI / MCP tab', async ({ page }) => {
    await mockSettings(page)
    await page.goto('/admin/settings/authentication/mcp')
    await expect(page.getByRole('heading', { level: 2, name: 'AI assistant connections' })).toBeVisible()
    await expect(page.getByRole('list', { name: 'Places an app may return to' }).getByRole('listitem')).toHaveCount(4)
    await noHorizontalScroll(page)
  })

  test('the org-wide view fits, and Disconnect everyone names its app', async ({ page }) => {
    const seen = await mockSettings(page)
    await page.goto('/admin/settings/authentication/connected-apps')
    await expect(page.getByRole('heading', { level: 2, name: 'Connected apps across the help desk' })).toBeVisible()
    await expect(page.getByText('2 connections').first()).toBeVisible()
    await noHorizontalScroll(page)

    await page.getByRole('button', { name: 'Disconnect everyone from Claude' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Disconnect everyone' }).click()
    await expect.poll(() => seen.filter((s) => s.method === 'DELETE')).toEqual([
      { method: 'DELETE', url: `/api/v1/admin/connections?client=${APP_A}` },
    ])
  })

  test('turning the switch off asks, and Yes sends the one call that names no app', async ({ page }) => {
    const seen = await mockSettings(page)
    await page.goto('/admin/settings/authentication/mcp')
    await page.getByRole('switch', { name: 'Let people connect AI assistants with their own account' }).click()
    await page.getByRole('button', { name: 'Save changes' }).last().click()
    const dialog = page.getByRole('dialog', { name: 'Also disconnect all 3 connections?' })
    await expect(dialog).toBeVisible()
    await noHorizontalScroll(page)
    expect(seen.filter((s) => s.method !== 'GET')).toEqual([])
    await dialog.getByRole('button', { name: 'Yes, disconnect all 3' }).click()
    await expect.poll(() => seen.filter((s) => s.method !== 'GET')).toEqual([
      { method: 'DELETE', url: '/api/v1/admin/connections' },
      { method: 'PATCH', url: JSON.stringify({ mcp_connections_enabled: false }) },
    ])
  })

  test('an entry the server would refuse is refused on the page, with the reason', async ({ page }) => {
    const seen = await mockSettings(page)
    await page.goto('/admin/settings/authentication/mcp')
    await page.getByRole('textbox', { name: 'Add a place an app may return to' }).fill('claude.ai:8443')
    await page.getByRole('button', { name: 'Add to the list' }).click()
    await expect(page.getByRole('alert')).toContainText('without a port')
    expect(seen.filter((s) => s.method !== 'GET')).toEqual([])
  })
})

test.describe('Admin -> a person -> Connected apps at 320px', () => {
  test('lists the person’s connections and Disconnect all ends them', async ({ page }) => {
    const seen = await mockUserPage(page)
    await page.goto(`/admin/users/${USER_ID}`)
    const card = page.locator('div.rounded-lg', { has: page.getByRole('heading', { name: 'Connected apps' }) }).last()
    await expect(card.getByText('claude-desktop').first()).toBeVisible()
    await expect(card.getByRole('link', { name: 'Show what this connection did' }).first()).toHaveAttribute(
      'href', '/admin/audit?credential_id=00000000-0000-4000-8000-000000000011',
    )
    await noHorizontalScroll(page)
    await card.getByRole('button', { name: 'Disconnect all apps' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Disconnect all' }).click()
    await expect.poll(() => seen.filter((s) => s.method === 'DELETE')).toEqual([
      { method: 'DELETE', url: `/api/v1/admin/users/${USER_ID}/connections` },
    ])
  })
})

// ── axe, both themes, 320px ───────────────────────────────────────────────────
const RULES = [
  'color-contrast', 'label', 'button-name', 'link-name', 'select-name', 'aria-allowed-attr', 'aria-allowed-role',
  'aria-command-name', 'aria-dialog-name', 'aria-hidden-body', 'aria-hidden-focus', 'aria-input-field-name',
  'aria-prohibited-attr', 'aria-required-attr', 'aria-required-children', 'aria-required-parent', 'aria-roles',
  'aria-toggle-field-name', 'aria-valid-attr', 'aria-valid-attr-value',
]

const STATES: {
  name: string
  url: string
  setup: (p: Page, t: Theme) => Promise<unknown>
  ready: (p: Page) => Promise<void>
  /** Only this part of the page is judged: the rest is not this package's (see the person's page). */
  include?: string
}[] = [
  {
    name: 'Account, connected apps',
    url: '/account',
    setup: (p, t) => mockAccount(p, t),
    // Scoped to the section: the Sign out everywhere control lists the apps again
    // in its own box (AppsBox, when the account holds a second factor).
    ready: (p) => expect(p.locator('#connected-apps').getByText('MCP Inspector')).toBeVisible(),
  },
  {
    name: 'Account, Disconnect dialog',
    url: '/account',
    setup: (p, t) => mockAccount(p, t),
    ready: async (p) => {
      await p.getByRole('button', { name: 'Disconnect MCP Inspector' }).click()
      await expect(p.getByRole('dialog')).toBeVisible()
    },
  },
  {
    name: 'Account, Sign out everywhere dialog with the box',
    url: '/account',
    setup: (p, t) => mockAccount(p, t),
    ready: async (p) => {
      await p.getByRole('button', { name: 'Sign out everywhere' }).click()
      await expect(p.getByRole('checkbox', { name: 'Also disconnect connected apps' })).toBeVisible()
    },
  },
  {
    name: 'Authentication, connected apps',
    url: '/admin/settings/authentication/connected-apps',
    setup: (p, t) => mockSettings(p, t),
    ready: (p) => expect(p.getByRole('button', { name: 'Disconnect everyone from Claude' })).toBeVisible(),
  },
  {
    name: 'Authentication, the switch is disabled with its reason',
    url: '/admin/settings/authentication/mcp',
    setup: async (p, t) => {
      await mockSettings(p, t, { mcp_connections_enabled: false })
      await p.route('**/api/v1/admin/settings/policy', (route) =>
        route.fulfill({ json: { step_up: [], server_kept: [], connections_base_url: { usable: false, reason: 'BASE_URL must use https: plain http is accepted only for localhost' } } }),
      )
    },
    ready: (p) => expect(p.getByText(/BASE_URL must use https/)).toBeVisible(),
  },
  {
    name: 'Authentication, the switch-off question',
    url: '/admin/settings/authentication/mcp',
    setup: (p, t) => mockSettings(p, t),
    ready: async (p) => {
      await p.getByRole('switch', { name: 'Let people connect AI assistants with their own account' }).click()
      await p.getByRole('button', { name: 'Save changes' }).last().click()
      await expect(p.getByRole('dialog', { name: /Also disconnect all/ })).toBeVisible()
    },
  },
  {
    name: 'Authentication, Disconnect everyone dialog',
    url: '/admin/settings/authentication/connected-apps',
    setup: (p, t) => mockSettings(p, t),
    ready: async (p) => {
      await p.getByRole('button', { name: 'Disconnect everyone from Claude' }).click()
      await expect(p.getByRole('dialog')).toBeVisible()
    },
  },
  {
    name: 'a person’s page, connected apps',
    url: `/admin/users/${USER_ID}`,
    setup: (p, t) => mockUserPage(p, t),
    ready: (p) => expect(p.getByText('claude-desktop').first()).toBeVisible(),
    // The Profile card above it has inputs whose <Label> is not tied to them
    // (label, select-name): an old finding on that page, reported, not hidden.
    include: '#user-connected-apps',
  },
]

for (const theme of ['light', 'dark'] as Theme[]) {
  test.describe(`axe, ${theme} theme, 320px`, () => {
    for (const s of STATES) {
      test(s.name, async ({ page }) => {
        await inTheme(page, theme)
        await s.setup(page, theme)
        await page.goto(s.url)
        await s.ready(page)
        await page.waitForLoadState('networkidle')
        expect(await page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark')
        const axe = new AxeBuilder({ page }).withRules(RULES)
        const { violations } = await (s.include ? axe.include(s.include) : axe).analyze()
        const found = violations.flatMap((v) =>
          v.nodes.map((n) => ({ rule: v.id, target: n.target.join(' '), why: n.failureSummary?.replace(/\s+/g, ' ') ?? '' })),
        )
        expect(found, JSON.stringify(found, null, 1)).toEqual([])
      })
    }
  })
}
