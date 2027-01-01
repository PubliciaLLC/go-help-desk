import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi, LONG_USER } from './mock'

// #594: People, Tickets and Integrations are hubs. Each page of a hub has its
// hub's tabs above the page's own heading. Layout tests and the things jsdom
// cannot do (a real keyboard, real history, real box sizes). Every backend call
// is mocked.

const HUBS = [
  { name: 'People', tabs: [['Users', '/admin/users'], ['Groups', '/admin/groups'], ['Roles', '/admin/roles']] },
  {
    name: 'Tickets',
    tabs: [
      ['Categories', '/admin/categories'], ['Statuses', '/admin/statuses'], ['Tags', '/admin/tags'],
      ['Custom Fields', '/admin/custom-fields'], ['Canned Responses', '/admin/canned-responses'], ['Routing', '/admin/routing'],
    ],
  },
  { name: 'Integrations', tabs: [['API Keys', '/admin/api-keys'], ['OAuth Clients', '/admin/oauth-clients'], ['Webhooks', '/admin/webhooks']] },
] as const

// A page's heading is its tab's label, except here.
const HEADINGS: Record<string, string> = { Statuses: 'Ticket Statuses' }

// Safari on macOS skips links with a bare Tab unless full keyboard access is on.
const tabKey = (browserName: string) => (browserName === 'webkit' && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab')

const bar = (page: Page, hub: string) => page.getByRole('navigation', { name: `${hub} pages` })
const tab = (page: Page, hub: string, label: string) => bar(page, hub).getByRole('link', { name: label, exact: true })

test.describe('every hub page shows its tabs and every tab opens its page', () => {
  for (const hub of HUBS) {
    test(hub.name, async ({ page }) => {
      await mockAdminApi(page, { short: true })
      await page.goto(hub.tabs[0][1])
      for (const [label, path] of hub.tabs) {
        // Followed by its tab, except the one the page opened on.
        if (path !== hub.tabs[0][1]) await tab(page, hub.name, label).click()
        await expect(page).toHaveURL(new RegExp(`${path}$`))
        await expect(bar(page, hub.name).getByRole('link')).toHaveText(hub.tabs.map(([l]) => l))
        await expect(tab(page, hub.name, label)).toHaveAttribute('aria-current', 'page')
        await expect(bar(page, hub.name).locator('[aria-current]')).toHaveCount(1)
        // The page's own heading is under the bar, not replaced by the hub name.
        // By name: pages load on demand, and until this one has, the address and
        // the bar already say it while the previous page is still on screen. A
        // box measured then is null if the pages swap under it.
        const heading = page.locator('main').getByRole('heading', { level: 1, name: HEADINGS[label] ?? label, exact: true })
        await expect(heading).toBeVisible()
        const barBox = await bar(page, hub.name).boundingBox()
        const h1Box = await heading.boundingBox()
        expect(barBox!.y, `${label}: the bar is above the heading`).toBeLessThan(h1Box!.y)
      }
    })
  }

  test("a user's page is under People, with Users current", async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto(`/admin/users/${LONG_USER.id}`)
    await expect(tab(page, 'People', 'Users')).toHaveAttribute('aria-current', 'true')
    await expect(tab(page, 'People', 'Groups')).not.toHaveAttribute('aria-current', /.*/)
  })

  test('a page with no hub (Audit Log, a settings page) has no hub bar', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/audit')
    await expect(page.locator('main h1').first()).toBeVisible()
    await expect(page.getByRole('navigation', { name: /^(People|Tickets|Integrations) pages$/ })).toHaveCount(0)
  })
})

test.describe('the keyboard', () => {
  test('following a tab with Enter keeps focus on the tab bar, and Tab reaches the next tab', async ({ page, browserName }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/users')
    await tab(page, 'People', 'Users').focus()
    await page.keyboard.press(tabKey(browserName))
    await expect(tab(page, 'People', 'Groups')).toBeFocused()

    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/admin\/groups$/)
    // The page was replaced; the bar on the new page has the focus.
    await expect(tab(page, 'People', 'Groups')).toHaveAttribute('aria-current', 'page')
    await expect(tab(page, 'People', 'Groups')).toBeFocused()

    await page.keyboard.press(tabKey(browserName))
    await expect(tab(page, 'People', 'Roles')).toBeFocused()
  })

  test('Back returns to the previous tab with focus on the bar', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/users')
    // The URL changes before the next page has loaded, so wait for each page's
    // own heading. Back before Roles has arrived only cancels the navigation:
    // the Groups page never left, and focus stays on the tab just pressed.
    const heading = (name: string) => page.getByRole('heading', { level: 1, name, exact: true })
    await tab(page, 'People', 'Groups').click()
    await expect(heading('Groups')).toBeVisible()
    await tab(page, 'People', 'Roles').click()
    await expect(heading('Roles')).toBeVisible()

    await page.goBack()
    await expect(page).toHaveURL(/\/admin\/groups$/)
    await expect(tab(page, 'People', 'Groups')).toHaveAttribute('aria-current', 'page')
    await expect(tab(page, 'People', 'Groups')).toBeFocused()
  })

  test('a page opened by typing its address does not take focus', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/groups')
    await expect(tab(page, 'People', 'Groups')).toHaveAttribute('aria-current', 'page')
    await expect(tab(page, 'People', 'Groups')).not.toBeFocused()
  })
})

test.describe('deep links', () => {
  test("the server notice's Open OAuth clients opens Integrations with OAuth Clients current", async ({ page }) => {
    await mockAdminApi(page, {
      short: true,
      warnings: { insecure_secrets: [], oauth_clients_without_groups: ['ci-bot'] },
    })
    await page.goto('/dashboard')
    const notices = page.getByRole('region', { name: 'Server notices' })
    await notices.getByRole('button', { name: /details/i }).click()
    await notices.getByRole('link', { name: 'Open OAuth clients' }).click()
    await expect(page).toHaveURL(/\/admin\/oauth-clients$/)
    await expect(tab(page, 'Integrations', 'OAuth Clients')).toHaveAttribute('aria-current', 'page')
  })

  test('/admin/custom-fields?field=<id> keeps the query and shows Tickets', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/custom-fields?field=fld-long')
    await expect(tab(page, 'Tickets', 'Custom Fields')).toHaveAttribute('aria-current', 'page')
    expect(new URL(page.url()).searchParams.get('field')).toBe('fld-long')
  })
})

test.describe('on a phone at 320 px', () => {
  test.use({ viewport: { width: 320, height: 740 }, hasTouch: true, isMobile: true })

  test('the bar scrolls inside its row, Routing is in view when open, tabs are 44 px', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/admin/routing')
    const nav = bar(page, 'Tickets')
    await expect(tab(page, 'Tickets', 'Routing')).toHaveAttribute('aria-current', 'page')

    // Six tabs do not fit 320 px, so the bar scrolls; the page does not.
    const sizes = await nav.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth, left: el.scrollLeft }))
    expect(sizes.scroll, 'the bar has nothing to scroll').toBeGreaterThan(sizes.client)
    expect(sizes.left, 'the bar was not scrolled to the current tab').toBeGreaterThan(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth), 'the page scrolls sideways').toBeLessThanOrEqual(320)

    const navBox = (await nav.boundingBox())!
    const routing = (await tab(page, 'Tickets', 'Routing').boundingBox())!
    expect(routing.x, 'Routing is cut off on the left').toBeGreaterThanOrEqual(navBox.x - 1)
    expect(routing.x + routing.width, 'Routing is cut off on the right').toBeLessThanOrEqual(navBox.x + navBox.width + 1)

    for (const [label] of HUBS[1].tabs) {
      const box = (await tab(page, 'Tickets', label).boundingBox())!
      expect(box.height, `${label} is shorter than 44 px`).toBeGreaterThanOrEqual(44)
      expect(box.width, `${label} is narrower than 44 px`).toBeGreaterThanOrEqual(44)
    }
  })
})
