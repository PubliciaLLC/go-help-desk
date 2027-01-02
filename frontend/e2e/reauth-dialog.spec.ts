import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockApi, ME_ADMIN } from './mock'

// 1.3.0 step-up: an action the server wants a fresh proof for answers 403
// reauth_required; the page opens "Confirm it's you", and the refused request is
// sent again once the person has proved it. Every backend call is mocked: this
// checks what the browser does with the answer, at the width where it matters.

const ADMIN = { ...ME_ADMIN, can_create_api_keys: true, api_key_max_lifetime_years: -1 }

async function setUp(page: Page, theme: 'light' | 'dark', me: Record<string, unknown> = {}) {
  await page.addInitScript((t) => {
    try {
      window.localStorage.setItem('ghd.theme', t)
    } catch {
      /* follows the device */
    }
  }, theme)
  await mockApi(page, { me: ADMIN })
  await page.route('**/api/v1/me', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: { ...ADMIN, theme, ...me } }) : route.fallback(),
  )
  await page.route('**/api/v1/me/api-keys/scopes', (route) =>
    route.fulfill({ json: [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }] }),
  )
  const posts: string[] = []
  await page.route('**/api/v1/me/api-keys', async (route) => {
    if (route.request().method() !== 'POST') return route.fulfill({ json: [] })
    posts.push('create')
    if (posts.length === 1) {
      return route.fulfill({
        status: 403,
        json: { error: { code: 'reauth_required', message: "Confirm it's you to continue." } },
      })
    }
    return route.fulfill({ status: 201, json: { id: 'k-1', name: 'ci', token: 'GHD_one_time_secret' } })
  })
  const reauths: unknown[] = []
  await page.route('**/api/v1/me/reauth', (route) => {
    reauths.push(route.request().postDataJSON())
    return route.fulfill({ status: 204 })
  })
  return { posts, reauths }
}

async function askForTheProof(page: Page) {
  await page.goto('/account')
  // The form sits behind the section's Add button (#871).
  await page.getByRole('button', { name: 'Add new key' }).first().click()
  await page.getByPlaceholder(/key name/i).fill('ci')
  await page.getByRole('checkbox', { name: 'tickets:read' }).check()
  await page.getByRole('button', { name: 'Create key' }).click()
  return page.getByRole('dialog', { name: "Confirm it's you" })
}

for (const theme of ['light', 'dark'] as const) {
  test.describe(`${theme} theme, 320px`, () => {
    test.use({ viewport: { width: 320, height: 640 }, colorScheme: 'light' })

    test('opens on 403, fits, passes axe, and sends the request again after the password', async ({ page }) => {
      const seen = await setUp(page, theme)
      const dialog = await askForTheProof(page)
      await expect(dialog).toBeVisible()
      await expect(dialog).toContainText("It's been more than 15 minutes since you last did.")
      // The run is only a dark run if the page is dark: a theme that failed to
      // apply would otherwise give two light runs and a green result.
      expect(await page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark')

      // The first field has the cursor, and nothing scrolls sideways.
      const password = dialog.getByLabel('Password')
      await expect(password).toBeFocused()
      expect(await page.evaluate(() => document.documentElement.scrollWidth), 'the page scrolls sideways').toBeLessThanOrEqual(320)
      const box = await dialog.boundingBox()
      expect(box && box.x >= 0 && box.x + box.width <= 320, `the dialog leaves the screen: ${JSON.stringify(box)}`).toBe(true)

      const { violations } = await new AxeBuilder({ page })
        .withRules(['color-contrast', 'label', 'button-name', 'aria-dialog-name', 'aria-hidden-focus', 'aria-valid-attr-value'])
        .analyze()
      expect(violations.map((v) => v.id + ' ' + v.nodes.map((n) => n.target.join(' ')).join(', '))).toEqual([])

      await password.fill('correct horse battery')
      await dialog.getByRole('button', { name: 'Confirm' }).click()
      await expect(page.getByText('GHD_one_time_secret')).toBeVisible()
      await expect(dialog).toBeHidden()
      expect(seen.reauths).toEqual([{ password: 'correct horse battery' }])
      expect(seen.posts).toHaveLength(2)
    })
  })
}

// The other ways to confirm, each as the server would list them for the
// account, at the narrowest width: nothing may scroll sideways, leave the screen
// or fail axe, in either theme.
const VARIANTS: Array<{ name: string; me: Record<string, unknown>; shows: (d: ReturnType<Page['getByRole']>) => Promise<void> }> = [
  {
    name: 'authenticator code',
    me: { reauth_methods: ['totp'] },
    shows: async (d) => {
      await expect(d.getByLabel('Code from your authenticator app')).toBeVisible()
      await expect(d.getByRole('button', { name: 'Verify' })).toBeVisible()
    },
  },
  {
    name: 'passkey and single sign-on',
    me: { reauth_methods: ['passkey', 'sso'], reauth_sso: 'oidc' },
    shows: async (d) => {
      await expect(d.getByRole('button', { name: 'Use a passkey' })).toBeVisible()
      await expect(d.getByRole('button', { name: 'Sign in again with your identity provider' })).toBeVisible()
    },
  },
  {
    name: 'every method',
    me: { reauth_methods: ['password', 'totp', 'passkey', 'sso'], reauth_sso: 'saml' },
    shows: async (d) => {
      await expect(d.getByLabel('Password')).toBeVisible()
      await expect(d.getByLabel('Code from your authenticator app')).toBeVisible()
      await expect(d.getByRole('button', { name: 'Use a passkey' })).toBeVisible()
    },
  },
  {
    name: 'no way to confirm',
    me: { reauth_methods: [] },
    shows: async (d) => {
      await expect(d).toContainText("You can't confirm it's you from here.")
      await expect(d.getByText('server unlock')).toBeVisible()
    },
  },
]

for (const theme of ['light', 'dark'] as const) {
  test.describe(`${theme} theme, other methods, 320px`, () => {
    test.use({ viewport: { width: 320, height: 640 }, colorScheme: 'light' })

    for (const v of VARIANTS) {
      test(`${v.name}: fits and passes axe`, async ({ page }) => {
        await setUp(page, theme, v.me)
        const dialog = await askForTheProof(page)
        await expect(dialog).toBeVisible()
        await v.shows(dialog)
        expect(await page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark')
        expect(await page.evaluate(() => document.documentElement.scrollWidth), 'the page scrolls sideways').toBeLessThanOrEqual(320)
        const box = await dialog.boundingBox()
        expect(box && box.x >= 0 && box.x + box.width <= 320, `the dialog leaves the screen: ${JSON.stringify(box)}`).toBe(true)
        const { violations } = await new AxeBuilder({ page })
          .withRules(['color-contrast', 'label', 'button-name', 'aria-dialog-name', 'aria-hidden-focus', 'aria-valid-attr-value'])
          .analyze()
        expect(violations.map((x) => x.id + ' ' + x.nodes.map((n) => n.target.join(' ')).join(', '))).toEqual([])
      })
    }
  })
}

// "Sign out everywhere" asks first, and its own request can be refused for a
// proof: the confirmation is still on screen when "Confirm it's you" opens over
// it. Focus and Escape must belong to the one on top.
test.describe('over another dialog', () => {
  test.use({ viewport: { width: 320, height: 640 } })

  async function setUpRevoke(page: Page) {
    const seen = await setUp(page, 'light')
    const revokes: number[] = []
    await page.route('**/api/v1/me/sessions/revoke', (route) => {
      revokes.push(revokes.length + 1)
      if (revokes.length === 1) {
        return route.fulfill({ status: 403, json: { error: { code: 'reauth_required', message: "Confirm it's you to continue." } } })
      }
      return route.fulfill({ status: 204 })
    })
    await page.goto('/account')
    await page.getByRole('button', { name: 'Sign out everywhere' }).click()
    const confirm = page.getByRole('dialog', { name: 'Sign out everywhere?' })
    await expect(confirm).toBeVisible()
    await confirm.getByRole('button', { name: 'Sign out everywhere' }).click()
    const reauth = page.getByRole('dialog', { name: "Confirm it's you" })
    await expect(reauth).toBeVisible()
    return { seen, revokes, confirm, reauth }
  }

  test('focus goes to the top dialog, and Escape closes only that one', async ({ page }) => {
    const { confirm, reauth, revokes } = await setUpRevoke(page)
    await expect(reauth.getByLabel('Password')).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(reauth).toBeHidden()
    // The confirmation underneath is still there, with the refusal in it.
    await expect(confirm).toBeVisible()
    await expect(confirm.getByRole('alert')).toContainText("Confirm it's you to continue.")
    expect(revokes).toHaveLength(1)
    await page.keyboard.press('Escape')
    await expect(confirm).toBeHidden()
  })

  test('proving it sends the request again and the confirmation finishes', async ({ page }) => {
    const { seen, revokes, reauth } = await setUpRevoke(page)
    await reauth.getByLabel('Password').fill('correct horse battery')
    await reauth.getByRole('button', { name: 'Confirm' }).click()
    await expect.poll(() => revokes.length).toBe(2)
    expect(seen.reauths).toEqual([{ password: 'correct horse battery' }])
    await page.waitForURL('**/login')
  })
})

test.describe('cancelling', () => {
  test.use({ viewport: { width: 320, height: 640 } })

  test('Escape closes it and the page shows the refusal like any other error', async ({ page }) => {
    const seen = await setUp(page, 'light')
    const dialog = await askForTheProof(page)
    await expect(dialog.getByLabel('Password')).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('alert')).toContainText("Confirm it's you to continue.")
    expect(seen.posts).toHaveLength(1)
    expect(seen.reauths).toEqual([])
  })
})
