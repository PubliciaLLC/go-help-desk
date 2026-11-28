import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import {
  mockApi,
  mockConnect,
  connectDetails,
  CONNECT_HANDLE,
  CONNECT_APP_CALLBACK,
  ME_REPORTER,
  ME_STAFF,
  ME_ADMIN,
} from './mock'

// H6: the consent page an app sends a person to. Everything the server says is
// mocked (the shapes are the contract's section 4.7), so this is about the page:
// it fits a 320 px phone, the flow works end to end in the browser, and axe finds
// nothing in either theme. Chromium only for axe, as in axe-theme.spec.ts.

test.use({ viewport: { width: 320, height: 640 } })

const URL = `/connect?request=${CONNECT_HANDLE}`

async function noHorizontalScroll(page: Page) {
  const wide = await page.evaluate(() => {
    const el = document.documentElement
    const main = document.querySelector('main')
    return { page: el.scrollWidth - el.clientWidth, main: main ? main.scrollWidth - main.clientWidth : 0 }
  })
  expect(wide.page, 'the page scrolls sideways at 320px').toBeLessThanOrEqual(0)
  expect(wide.main, 'main is wider than its box at 320px').toBeLessThanOrEqual(0)
}

test.describe('the consent flow at 320px', () => {
  test('a requester allows read and write; the app gets the answer and the tab says it can close', async ({ page }) => {
    await mockApi(page, { me: ME_REPORTER })
    const sent = await mockConnect(page, connectDetails('user', { existing_connections: 1 }))
    await page.goto(URL)

    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Connect an app to Go Help Desk')
    await expect(page.getByText('First time on this help desk.')).toBeVisible()
    await expect(page.getByText('See your tickets, their replies, and the list of files attached to them.').first()).toBeVisible()
    await expect(page.getByRole('radio', { name: /Read and write/ })).toBeChecked()
    await noHorizontalScroll(page)

    // Both buttons are on screen without scrolling the page sideways, and big enough to tap.
    for (const name of ['Allow', 'Cancel']) {
      const box = await page.getByRole('button', { name }).boundingBox()
      expect(box!.x).toBeGreaterThanOrEqual(0)
      expect(box!.x + box!.width).toBeLessThanOrEqual(320)
      expect(box!.height).toBeGreaterThanOrEqual(40)
    }

    await page.getByRole('checkbox', { name: 'Also disconnect my older connections to this app' }).check()
    const navigated = page.waitForRequest((r) => r.url().startsWith(CONNECT_APP_CALLBACK))
    await page.getByRole('button', { name: 'Allow' }).click()
    const req = await navigated
    expect(req.url()).toContain('code=abc')

    expect(sent.map((s) => s.path)).toEqual(['/connect/request', '/connect/approve'])
    expect(sent[0].body).toEqual({ handle: CONNECT_HANDLE })
    expect(sent[1].body).toEqual({
      handle: CONNECT_HANDLE,
      scopes: ['tickets:read', 'tickets:write'],
      role: 'user',
      disconnect_older: true,
    })
    await expect(page.getByRole('status')).toContainText('You can close this tab')
    await expect(page.getByRole('button', { name: 'Allow' })).toBeDisabled()
    await expect(page.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  })

  test('staff start on read only, are warned, and can choose to write', async ({ page }) => {
    await mockApi(page, { me: ME_STAFF })
    const sent = await mockConnect(page, connectDetails('staff'))
    await page.goto(URL)

    await expect(page.getByRole('radio', { name: /Read only/ })).toBeChecked()
    await expect(page.getByText(/can try to instruct the assistant; anything it replies is emailed/)).toBeVisible()
    await noHorizontalScroll(page)

    await page.getByRole('button', { name: 'Allow' }).click()
    await expect(page.getByRole('status')).toContainText('You can close this tab')
    expect(sent[1].body).toMatchObject({ scopes: ['tickets:read'], role: 'staff', disconnect_older: false })
  })

  test('Cancel tells the app, and the tab says it can close', async ({ page }) => {
    await mockApi(page, { me: ME_REPORTER })
    const sent = await mockConnect(page, connectDetails('user'))
    await page.goto(URL)
    const navigated = page.waitForRequest((r) => r.url().startsWith(CONNECT_APP_CALLBACK))
    await page.getByRole('button', { name: 'Cancel' }).click()
    expect((await navigated).url()).toContain('error=access_denied')
    expect(sent[1]).toEqual({ path: '/connect/deny', body: { handle: CONNECT_HANDLE } })
    await expect(page.getByRole('status')).toContainText('You can close this tab')
  })

  test('without a session the page sends the person to sign in and keeps the way back', async ({ page }) => {
    await mockApi(page)
    await mockConnect(page, { status: 401, json: { error: { code: 'unauthorized', message: 'sign in' } } })
    await page.route('**/api/v1/me', (route) => route.fulfill({ status: 401, json: { error: { code: 'unauthorized', message: 'no' } } }))
    await page.goto(URL)
    await page.waitForURL('**/login')
    const kept = await page.evaluate(() => sessionStorage.getItem('ghd:return-to'))
    expect(kept).toBe(URL)
  })

  test('an app on this computer is called that, and warned about', async ({ page }) => {
    await mockApi(page, { me: ME_REPORTER })
    await mockConnect(
      page,
      connectDetails('user', {
        redirect: { kind: 'loopback', host: '127.0.0.1', registrable_domain: '', uri: 'http://127.0.0.1:6274/oauth/callback' },
      }),
    )
    await page.goto(URL)
    await expect(page.getByText('an app on this computer', { exact: true })).toBeVisible()
    await expect(page.getByText(/any program on this computer can claim to be this app/)).toBeVisible()
    await noHorizontalScroll(page)
  })

  test('an error request shows the error and a link back to the app', async ({ page }) => {
    await mockApi(page)
    await mockConnect(page, {
      error: 'invalid_scope',
      return_to: `${CONNECT_APP_CALLBACK}?error=invalid_scope&state=s&iss=x`,
      return_host: 'app.example.test',
    })
    await page.goto(URL)
    await expect(page.getByRole('alert')).toContainText('asked for access this help desk does not offer')
    await expect(page.getByRole('link', { name: 'Return to app.example.test' })).toHaveAttribute(
      'href',
      `${CONNECT_APP_CALLBACK}?error=invalid_scope&state=s&iss=x`,
    )
    await noHorizontalScroll(page)
  })

  test('a long app name and a long host wrap instead of widening the page', async ({ page }) => {
    await mockApi(page, { me: ME_ADMIN })
    await mockConnect(
      page,
      connectDetails('admin', {
        client_name: 'N'.repeat(120),
        redirect: {
          kind: 'web',
          host: 'a'.repeat(50) + '.' + 'b'.repeat(50) + '.example.com',
          registrable_domain: 'example.com',
          uri: 'https://' + 'a'.repeat(50) + '.' + 'b'.repeat(50) + '.example.com/' + 'p'.repeat(200),
        },
      }),
    )
    await page.goto(URL)
    await page.getByText('Details').click()
    await expect(page.getByRole('button', { name: 'Allow' })).toBeVisible()
    await noHorizontalScroll(page)
  })
})

// ── axe, both themes ─────────────────────────────────────────────────────────
// The same rules as axe-theme.spec.ts: contrast, labels, names and every aria-* rule.
const RULES = [
  'color-contrast',
  'label',
  'button-name',
  'link-name',
  'aria-allowed-attr',
  'aria-allowed-role',
  'aria-hidden-body',
  'aria-hidden-focus',
  'aria-input-field-name',
  'aria-prohibited-attr',
  'aria-required-attr',
  'aria-required-children',
  'aria-required-parent',
  'aria-roles',
  'aria-valid-attr',
  'aria-valid-attr-value',
]

type Theme = 'light' | 'dark'

const STATES: { name: string; setup: (page: Page, theme: Theme) => Promise<void>; ready: (page: Page) => Promise<void> }[] = [
  {
    name: 'requester, with older connections',
    setup: async (page, theme) => {
      await mockApi(page, { me: { ...ME_REPORTER, theme } })
      await mockConnect(page, connectDetails('user', { existing_connections: 2 }))
    },
    ready: (p) => expect(p.getByRole('button', { name: 'Allow' })).toBeVisible(),
  },
  {
    name: 'administrator, warning and details open',
    setup: async (page, theme) => {
      await mockApi(page, { me: { ...ME_ADMIN, theme } })
      await mockConnect(page, connectDetails('admin'))
    },
    ready: async (p) => {
      await p.getByText('Details').click()
      await expect(p.getByText(/can try to instruct the assistant/)).toBeVisible()
    },
  },
  {
    name: 'an app on this computer',
    setup: async (page, theme) => {
      await mockApi(page, { me: { ...ME_STAFF, theme } })
      await mockConnect(
        page,
        connectDetails('staff', {
          redirect: { kind: 'loopback', host: '127.0.0.1', registrable_domain: '', uri: 'http://127.0.0.1:6274/cb' },
        }),
      )
    },
    ready: (p) => expect(p.getByText(/any program on this computer/)).toBeVisible(),
  },
  {
    name: 'an error request',
    setup: async (page, theme) => {
      await mockApi(page, { me: { ...ME_REPORTER, theme } })
      await mockConnect(page, { error: 'invalid_scope', return_to: `${CONNECT_APP_CALLBACK}?error=invalid_scope`, return_host: 'app.example.test' })
    },
    ready: (p) => expect(p.getByRole('link', { name: /Return to/ })).toBeVisible(),
  },
]

for (const theme of ['light', 'dark'] as Theme[]) {
  test.describe(`axe, ${theme} theme, 320px`, () => {
    test.use({ colorScheme: 'light' })
    for (const s of STATES) {
      test(s.name, async ({ page }) => {
        await page.addInitScript((t) => {
          try {
            window.localStorage.setItem('ghd.theme', t)
          } catch {
            /* the page then follows the device, which is light here */
          }
        }, theme)
        await s.setup(page, theme)
        await page.goto(URL)
        await s.ready(page)
        await page.waitForLoadState('networkidle')
        expect(await page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark')
        const { violations } = await new AxeBuilder({ page }).withRules(RULES).analyze()
        const found = violations.flatMap((v) =>
          v.nodes.map((n) => ({ rule: v.id, target: n.target.join(' '), why: n.failureSummary?.replace(/\s+/g, ' ') ?? '' })),
        )
        expect(found, JSON.stringify(found, null, 1)).toEqual([])
      })
    }
  })
}
