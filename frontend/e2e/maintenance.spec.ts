import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockApi, ME_STAFF, TICKETS } from './mock'

// #873 PR3: an already-open tab when the server starts waiting for
// `server rotate-secrets`. The server answers every API call 503 `maintenance`,
// and /health says maintenance. The tab shows the maintenance screen (not the
// app, and not the sign-in page), then reloads by itself once /health says ok.
// The reloaded page's first API call is refused (the old cookie does not open
// under the new key), and the person signs in again.
//
// Every backend call is mocked here: this checks what the browser does with the
// answers. The compose-backed run (rotate-secrets for real) is a manual check.

type Stage = { down: boolean; healthy: boolean; signedIn: boolean }

async function serveBackend(page: Page, stage: Stage) {
  await mockApi(page, { me: ME_STAFF })
  // Registered after mockApi, so it is asked first; anything it does not
  // answer falls back to the fixtures.
  await page.route('**/api/v1/**', (route) => {
    if (stage.down) {
      return route.fulfill({
        status: 503,
        json: { error: { code: 'maintenance', message: 'Maintenance in progress. Try again later.' } },
      })
    }
    if (!stage.signedIn) {
      return route.fulfill({
        status: 401,
        json: { error: { code: 'unauthenticated', message: 'Sign in again.' } },
      })
    }
    return route.fallback()
  })
  await page.route('**/health', (route) =>
    stage.healthy
      ? route.fulfill({ json: { status: 'ok' } })
      : route.fulfill({ status: 503, json: { status: 'maintenance' } }),
  )
}

test.describe('an open tab during maintenance', () => {
  test.setTimeout(60_000)

  test('shows the maintenance screen, then reloads and asks for a sign-in once', async ({ page }) => {
    const stage: Stage = { down: false, healthy: false, signedIn: true }
    await serveBackend(page, stage)
    // The clock runs the screen's 15-second check without the test waiting for it.
    await page.clock.install()

    await page.goto('/tickets')
    await expect(page.getByRole('link', { name: TICKETS[0].subject })).toBeVisible()

    // The server starts waiting: the next API call is refused for maintenance.
    stage.down = true
    await page.evaluate(() => {
      window.history.pushState({}, '', '/dashboard')
      window.dispatchEvent(new PopStateEvent('popstate'))
    })

    const heading = page.getByRole('heading', { name: 'Maintenance in progress' })
    await expect(heading).toBeVisible()
    await expect(heading).toBeFocused()
    await expect(page.getByRole('link', { name: TICKETS[0].subject })).toHaveCount(0)
    expect(new URL(page.url()).pathname).toBe('/dashboard')

    const scan = await new AxeBuilder({ page }).analyze()
    expect(scan.violations).toEqual([])

    // The rotation commits: the waiting server answers ok, and the tab reloads.
    // After the reload the old cookie no longer opens, so the first API call is
    // refused and the person lands on the sign-in page, once.
    stage.down = false
    stage.healthy = true
    stage.signedIn = false
    await page.clock.runFor(15_000)
    await page.waitForURL(/\/login(\?|$)/)
    expect(new URL(page.url()).pathname).toBe('/login')
    await expect(page.getByText('Maintenance in progress')).toHaveCount(0)
  })

  test('keeps the screen while /health still says maintenance', async ({ page }) => {
    const stage: Stage = { down: true, healthy: false, signedIn: true }
    await serveBackend(page, stage)
    await page.clock.install()
    await page.goto('/tickets')
    await expect(page.getByRole('heading', { name: 'Maintenance in progress' })).toBeVisible()

    await page.clock.runFor(15_000)
    await expect(page.getByRole('status')).toHaveText('Still in maintenance. Checking again in 30 seconds.')
    expect(new URL(page.url()).pathname).toBe('/tickets')
  })
})
