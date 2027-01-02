import AxeBuilder from '@axe-core/playwright'
import { readFileSync } from 'fs'
import { fileURLToPath } from 'url'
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
    await expect(page.getByRole('status')).toHaveText('Still in maintenance. Checking again in 15 seconds.')
    expect(new URL(page.url()).pathname).toBe('/tickets')
  })
})

// The server's own page (backend/internal/maintenance/maintenance.html), served
// for any request while the secrets wait. It polls /health every 15 seconds with
// a 5-second abort, like the app's screen, so one hung request cannot stop it.
test.describe('the server maintenance page', () => {
  test.setTimeout(60_000)

  test('gives up a hung health check after 5 seconds and polls again', async ({ page }) => {
    const html = readFileSync(
      fileURLToPath(new URL('../../backend/internal/maintenance/maintenance.html', import.meta.url)),
      'utf8',
    )
    await page.route('**/', (route) =>
      route.fulfill({ status: 503, contentType: 'text/html', body: html }),
    )
    let hits = 0
    // The first check never answers. Only the page's own abort ends it.
    await page.route('**/health', () => {
      hits++
    })
    await page.clock.install()
    await page.goto('/')

    await page.clock.runFor(15_000)
    await expect.poll(() => hits).toBe(1)
    // The page's abort is due 5 seconds after the check began.
    await page.clock.runFor(5_000)
    // Once the abort has been handled the next check is due 15 seconds later;
    // advancing the clock again until it fires avoids racing the page's schedule.
    await expect
      .poll(async () => {
        await page.clock.runFor(15_000)
        return hits
      })
      .toBe(2)
  })

  test('keeps polling past an hour and reloads once /health says ok', async ({ page }) => {
    const html = readFileSync(
      fileURLToPath(new URL('../../backend/internal/maintenance/maintenance.html', import.meta.url)),
      'utf8',
    )
    let documents = 0
    await page.route('**/', (route) => {
      documents++
      return route.fulfill({ status: 503, contentType: 'text/html', body: html })
    })
    let healthy = false
    let hits = 0
    await page.route('**/health', (route) => {
      hits++
      return healthy
        ? route.fulfill({ json: { status: 'ok' } })
        : route.fulfill({ status: 503, json: { status: 'maintenance' } })
    })
    await page.clock.install()
    await page.goto('/')
    expect(documents).toBe(1)

    // Each poll of the loop advances the clock 15 seconds, so the page's next
    // check fires once its timer is registered, whatever the order of events.
    const tick = async (until: () => boolean) => {
      await expect
        .poll(async () => {
          await page.clock.runFor(15_000)
          return until()
        }, { timeout: 20_000 })
        .toBe(true)
    }
    const before = hits
    await tick(() => hits > before)

    // The server stays in maintenance for more than an hour of the tab's time.
    // A page that stopped polling after an hour would never see the ok below.
    await page.clock.fastForward(60 * 60 * 1000 + 60_000)
    await tick(() => hits > before + 1)

    healthy = true
    await tick(() => documents > 1)
    expect(hits).toBeGreaterThan(before + 1)
  })
})
