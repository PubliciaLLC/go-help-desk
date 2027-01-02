import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi } from './mock'

// #872 PR 4: System -> Email -> Sending on a phone. The backend is a stateful
// mock of the five routes that answers as the server does: every one of them
// asks for a fresh proof first (stepUpAlways), a test fails at sign-in until the
// password is right, and a changed host without the password is refused under
// Password (Rule P). The messages are the server's own.

const CORRECT = 'correct horse battery'
const ADMIN_PASSWORD = 'admin password'

type View = {
  source: 'none' | 'environment' | 'settings'
  enabled: boolean
  on: boolean
  configured: boolean
  config: { host: string; port: number; user: string; from: string; security: string }
  password_set: boolean
  password_unreadable: boolean
  environment: { claims: boolean; missing: string[]; ignored: string[] }
  stored: { host: string | null; password_set: boolean }
  stored_overridden: boolean
}

const UNSET: View = {
  source: 'none',
  enabled: true,
  on: false,
  configured: false,
  config: { host: '', port: 587, user: '', from: '', security: 'auto' },
  password_set: false,
  password_unreadable: false,
  environment: { claims: false, missing: [], ignored: [] },
  stored: { host: null, password_set: false },
  stored_overridden: false,
}

// The environment sets the whole server (claims) with the defaults: Auto.
const FROM_ENVIRONMENT: View = {
  ...UNSET,
  source: 'environment',
  on: true,
  configured: true,
  config: { host: 'mail.internal', port: 25, user: '', from: 'help@example.com', security: 'auto' },
  environment: { claims: true, missing: [], ignored: [] },
  stored: { host: null, password_set: false },
}

const PROOF_NEEDED = { status: 403, json: { error: { code: 'reauth_required', message: "Confirm it's you to continue." } } }

async function setUp(page: Page, start: View) {
  await mockAdminApi(page)
  const state: { view: View; reauthed: boolean; savedPassword?: string; puts: unknown[] } = {
    view: start,
    reauthed: false,
    puts: [],
  }
  // Registered after mockAdminApi, so these answer first.
  await page.route('**/api/v1/me/reauth', (route) => {
    state.reauthed = true
    return route.fulfill({ status: 204 })
  })
  await page.route('**/api/v1/admin/email/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    const method = req.method()
    if (method === 'GET' && path === '/api/v1/admin/email/smtp') return route.fulfill({ json: state.view })
    // Every write and the test need a fresh proof; once given, it is fresh for the run.
    if (method !== 'GET' && !state.reauthed) return route.fulfill(PROOF_NEEDED)

    if (method === 'PUT' && path === '/api/v1/admin/email/smtp') {
      const body = req.postDataJSON() as { host: string; port: number; user: string; from: string; security: string; password?: string }
      state.puts.push(body)
      // Rule P: a saved password belongs to the server it was entered for.
      if (body.password === undefined && state.savedPassword !== undefined && body.host !== state.view.config.host) {
        return route.fulfill({
          status: 400,
          json: {
            error: {
              code: 'smtp_password_required',
              message: 'The saved password is only sent to the server it was entered for. Enter it again for the new server.',
            },
          },
        })
      }
      if (body.password !== undefined) state.savedPassword = body.password || undefined
      state.view = {
        ...state.view,
        source: 'settings',
        configured: true,
        on: state.view.enabled,
        config: { host: body.host, port: body.port, user: body.user, from: body.from, security: body.security },
        password_set: state.savedPassword !== undefined,
        stored: { host: body.host, password_set: state.savedPassword !== undefined },
      }
      return route.fulfill({ json: state.view })
    }
    if (method === 'PUT' && path === '/api/v1/admin/email/sending') {
      const { enabled } = req.postDataJSON() as { enabled: boolean }
      state.view = { ...state.view, enabled, on: enabled && state.view.configured }
      return route.fulfill({ json: state.view })
    }
    if (method === 'POST' && path === '/api/v1/admin/email/smtp/test') {
      const body = req.postDataJSON() as { to: string; draft?: { password?: string; host: string } }
      const password = body.draft ? (body.draft.password ?? state.savedPassword) : state.savedPassword
      const host = body.draft?.host ?? state.view.config.host
      if (password !== CORRECT) {
        // The server's own answer for a refused sign-in: the reply code and the text it gives.
        return route.fulfill({
          json: { ok: false, stage: 'auth', tls: 'starttls', authenticated: false, code: 535, message: 'SMTP auth: the server replied with code 535' },
        })
      }
      // A success has no reply code and no message.
      return route.fulfill({ json: { ok: true, stage: 'done', tls: 'starttls', authenticated: true, code: null, message: '', host, to: body.to } })
    }
    return route.fallback()
  })
  return state
}

async function proveIt(page: Page) {
  const dialog = page.getByRole('dialog', { name: "Confirm it's you" })
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('Password').fill(ADMIN_PASSWORD)
  await dialog.getByRole('button', { name: 'Confirm' }).click()
  await expect(dialog).toBeHidden()
}

const AXE_RULES = ['color-contrast', 'label', 'button-name', 'aria-dialog-name', 'aria-hidden-focus', 'aria-valid-attr-value']

test.describe('Sending, 320px, touch', () => {
  test.use({ viewport: { width: 320, height: 640 }, hasTouch: true, isMobile: true })

  test('set up, test, save, confirm it is you, switch off', async ({ page }) => {
    const state = await setUp(page, UNSET)
    await page.goto('/admin/settings/email/sending')
    await expect(page.getByRole('heading', { level: 1, name: 'Email' })).toBeVisible()
    await expect(page.getByText('Email is not set up, so nothing is sent.')).toBeVisible()

    await page.getByLabel('Host').fill('mail.example.com')
    await page.getByLabel('User name').fill('help')
    await page.getByLabel('Password').fill('wrong password')
    await page.getByLabel('From address').fill('help@example.com')

    // The first test asks for a fresh proof, then sends the form as it stands. Sign-in fails.
    await page.getByRole('button', { name: 'Send test' }).click()
    await proveIt(page)
    await expect(page.getByText('Signing in failed. Check the user name and password.')).toBeVisible()
    await expect(page.getByText('The connection was encrypted (STARTTLS) and not signed in.')).toBeVisible()

    // The password is corrected, and the same test is accepted.
    await page.getByLabel('Password').fill(CORRECT)
    await page.getByRole('button', { name: 'Send test' }).click()
    await expect(page.getByText('mail.example.com accepted the message for')).toBeVisible()

    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Saved.' })).toBeVisible()
    await expect(page.getByText('Email is sent through mail.example.com.')).toBeVisible()

    // Rule P: a changed host without the password is refused under Password, and the focus goes there.
    await page.getByLabel('Host').fill('other.example.com')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('The saved password is only sent to the server it was entered for.')).toBeVisible()
    await expect(page.getByLabel('Password')).toBeFocused()
    await page.getByLabel('Password').fill(CORRECT)
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Saved.' })).toBeVisible()
    expect(state.puts).toHaveLength(3)

    // The switch saves at once and the status line says what that means.
    await page.getByRole('switch').click()
    await expect(page.getByText('Sending is off. Sign-up, guest links, password reset and copy recipients do not work until it is on again.')).toBeVisible()
    expect(state.view.enabled).toBe(false)

    const { violations } = await new AxeBuilder({ page }).withRules(AXE_RULES).analyze()
    expect(violations.map((v) => v.id + ' ' + v.nodes.map((n) => n.target.join(' ')).join(', '))).toEqual([])

    expect(await page.evaluate(() => document.documentElement.scrollWidth), 'the page scrolls sideways').toBeLessThanOrEqual(320)

    // Every button is a finger's width tall. The switch is the shared 24px one, as on every settings page.
    const buttons = page.locator('main button:not([role="switch"]), main [role="button"]')
    const count = await buttons.count()
    expect(count).toBeGreaterThan(0)
    for (let i = 0; i < count; i++) {
      const box = await buttons.nth(i).boundingBox()
      expect(box?.height ?? 0, `button ${i} is ${box?.height}px tall`).toBeGreaterThanOrEqual(44)
    }
  })

  test('save asks for the proof when it is the first change', async ({ page }) => {
    const state = await setUp(page, UNSET)
    await page.goto('/admin/settings/email/sending')
    await expect(page.getByRole('heading', { level: 1, name: 'Email' })).toBeVisible()
    await page.getByLabel('Host').fill('mail.example.com')
    await page.getByLabel('From address').fill('help@example.com')
    await page.getByRole('button', { name: 'Save' }).click()
    await proveIt(page)
    await expect(page.getByRole('status').filter({ hasText: 'Saved.' })).toBeVisible()
    expect(state.puts).toHaveLength(1)
  })

  test('the environment sets the server: no form, and the switch works both ways', async ({ page }) => {
    const state = await setUp(page, FROM_ENVIRONMENT)
    await page.goto('/admin/settings/email/sending')
    await expect(page.getByRole('heading', { level: 1, name: 'Email' })).toBeVisible()
    await expect(page.getByText("Managed by the server's environment (docker/.env).")).toBeVisible()

    // Only the address the test goes to can be typed into.
    await expect(page.getByRole('main').getByRole('textbox')).toHaveCount(1)
    await expect(page.getByRole('main').getByRole('textbox', { name: 'Send to' })).toBeVisible()

    await page.getByRole('switch').click()
    await proveIt(page)
    await expect(page.getByText(/Sending is off/)).toBeVisible()
    await page.getByRole('switch').click()
    await expect(page.getByText('Email is sent through mail.internal.')).toBeVisible()
    expect(state.view.enabled).toBe(true)
    expect(await page.evaluate(() => document.documentElement.scrollWidth), 'the page scrolls sideways').toBeLessThanOrEqual(320)
  })
})
