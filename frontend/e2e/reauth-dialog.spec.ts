import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockApi, ME_ADMIN } from './mock'

// 1.3.0 step-up: an action the server wants a fresh proof for answers 403
// reauth_required; the page opens "Confirm it's you", and the refused request is
// sent again once the person has proved it. Every backend call is mocked: this
// checks what the browser does with the answer, at the width where it matters.

const ADMIN = { ...ME_ADMIN, can_create_api_keys: true, api_key_max_lifetime_years: -1 }

async function setUp(page: Page, theme: 'light' | 'dark') {
  await page.addInitScript((t) => {
    try {
      window.localStorage.setItem('ghd.theme', t)
    } catch {
      /* follows the device */
    }
  }, theme)
  await mockApi(page, { me: ADMIN })
  await page.route('**/api/v1/me', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: { ...ADMIN, theme } }) : route.fallback(),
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
