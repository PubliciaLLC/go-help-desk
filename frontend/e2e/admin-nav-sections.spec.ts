import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi, mockApi, ME_REPORTER, ME_STAFF } from './mock'

// The admin sidebar is one expanding Admin item: People, Tickets and
// Integrations are one link each (their pages are tabs, #594), then System is
// one collapsible section of nine links (#674). Layout tests only: the
// component tests (src/components/AdminNavSections.test.tsx) own who sees
// what; this file owns what jsdom cannot compute, which is whether the
// headings actually fit on a laptop screen, and whether a real browser lets
// you reach every page through them.

const HUBS = [
  { name: 'People', links: [['Users', '/admin/users'], ['Groups', '/admin/groups'], ['Roles', '/admin/roles']] },
  {
    name: 'Tickets',
    links: [
      ['Categories', '/admin/categories'], ['Statuses', '/admin/statuses'], ['Tags', '/admin/tags'],
      ['Custom Fields', '/admin/custom-fields'], ['Canned Responses', '/admin/canned-responses'], ['Routing', '/admin/routing'],
    ],
  },
  {
    name: 'Integrations',
    links: [['API Keys', '/admin/api-keys'], ['OAuth Clients', '/admin/oauth-clients'], ['Webhooks', '/admin/webhooks']],
  },
] as const

const SYSTEM = {
  name: 'System',
  links: [
    ['General', '/admin/settings/general'], ['Features', '/admin/settings/features'],
    ['Branding', '/admin/settings/branding'], ['Email', '/admin/settings/email'],
    ['File Attachments', '/admin/settings/attachments'], ['Guest Access', '/admin/settings/guest-access'],
    ['Authentication', '/admin/settings/authentication'], ['Privacy', '/admin/settings/privacy'],
    ['Audit Log', '/admin/audit'],
  ],
} as const

// The collapsed server-notice bar above the shell: two problems, so the bar
// is showing and eats its share of the height, which is what the fit test is
// about. Collapsed it is one slim line.
async function showServerNotices(page: Page) {
  await page.route('**/api/v1/admin/security-warnings', (route) =>
    route.fulfill({
      json: {
        insecure_secrets: [],
        attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' },
        attachment_storage: { writable: false, problem: 'permission denied' },
        passkeys: { available: false, reason: 'BASE_URL host example.internal has no public suffix' },
      },
    }),
  )
}

async function openAdmin(page: Page, path: string) {
  await mockAdminApi(page, { short: true })
  await showServerNotices(page)
  await page.goto(path)
}

// Room to spare, not just a fit. Every heading, and the last link, must sit
// this far above the bottom of the nav.
const HEADROOM = 24

// The tallest a row of the sidebar is on a fine pointer: the dense links and
// the Admin toggle are 28px (one 20px line and 4px above and below). A row
// taller than this has a label on a second line. The sidebar budget is counted
// in one-line rows, and which labels wrap depends on the font: on the Linux CI
// runner, where system-ui is DejaVu Sans, "Canned Responses" (132.6px) once did
// not fit the 130px beside its icon, the Tickets section came out 20px taller,
// and System lost its headroom at 768 (16px of 24) while the same page passed
// on a Mac. The fit has to hold in the widest default sans-serif, so a label
// that wraps is its own failure, and says which one.
const ONE_LINE_ROW = 28

test.describe('the headings fit with headroom to spare, notice bar showing', () => {
  // One page in each hub and one in System, so each state of the sidebar gets
  // its turn. System is the long one (nine links, #674) and decides the height;
  // a hub page has only the three hub links and the closed System heading.
  const pages = [
    { open: 'People', path: '/admin/users' },
    { open: 'Tickets', path: '/admin/categories' },
    { open: 'Integrations', path: '/admin/webhooks' },
    { open: 'System', path: '/admin/settings/general' },
  ]
  for (const height of [768, 800, 900]) {
    for (const p of pages) {
      test(`1440x${height}, on ${p.path}`, async ({ page }) => {
        await page.setViewportSize({ width: 1440, height })
        await openAdmin(page, p.path)
        await expect(page.getByText(/2 server problems need attention/)).toBeVisible()

        const nav = page.locator('aside nav')
        // Admin is open, and System only on a System page: this is the state
        // the budget is for.
        await expect(nav.getByRole('button', { name: 'Admin', exact: true })).toHaveAttribute('aria-expanded', 'true')
        await expect(nav.getByRole('button', { name: 'System', exact: true })).toHaveAttribute('aria-expanded', String(p.open === 'System'))

        const wrapped = await nav.evaluate((el, oneLine) =>
          Array.from(el.querySelectorAll('a, button'))
            .filter((e) => e.getClientRects().length > 0 && e.getBoundingClientRect().height > oneLine)
            .map((e) => e.textContent?.trim()),
        ONE_LINE_ROW)
        expect(wrapped, 'these sidebar labels wrap onto a second line, which the 768px budget does not allow').toEqual([])

        const navBox = (await nav.boundingBox())!
        const navBottom = navBox.y + navBox.height
        const headroom: Record<string, number> = {}
        const controls = [
          nav.getByRole('button', { name: 'Admin', exact: true }),
          ...HUBS.map((h) => nav.getByRole('link', { name: h.name, exact: true })),
          nav.getByRole('button', { name: 'System', exact: true }),
        ]
        for (const [i, c] of controls.entries()) {
          const name = ['Admin', ...HUBS.map((h) => h.name), 'System'][i]
          // IntersectionObserver honours clipping by the nav's own scroll box,
          // which a plain bounding-box comparison with the window would not.
          await expect(c, `${name} is not fully visible`).toBeInViewport({ ratio: 1 })
          const box = (await c.boundingBox())!
          expect(box.y, `${name} is above the nav`).toBeGreaterThanOrEqual(navBox.y)
          expect(box.y + box.height, `${name} is below the window`).toBeLessThanOrEqual(height)
          headroom[name] = navBottom - (box.y + box.height)
        }
        if (p.open === 'System' && height <= 800) {
          // The one case DESIGN.md (#674, Sidebar) allows to relax: System's
          // nine links can run past the bottom of the nav at 768 and at 800, which
          // scrolls. The assertion for it is that the current link is fully
          // in view, and NavItem brings that link into view on arrival. At
          // every other height, System keeps the full last-link assertion.
          await expect(nav.getByRole('link', { name: 'General', exact: true }), 'current link is not fully in view')
            .toBeInViewport({ ratio: 1 })
        } else {
          // The last thing in the nav is a link.
          const lastLinkBottom = await nav.evaluate((el) =>
            Math.max(...Array.from(el.querySelectorAll('a')).filter((a) => a.getClientRects().length > 0).map((a) => a.getBoundingClientRect().bottom)),
          )
          headroom['last link'] = navBottom - lastLinkBottom
        }

        for (const [name, room] of Object.entries(headroom)) {
          expect(room, `${name} has ${Math.round(room)}px above the bottom of the nav; wants ${HEADROOM}`).toBeGreaterThanOrEqual(HEADROOM)
        }
        // In the log, so a run on a different machine says how much room it had.
        console.log(`headroom 1440x${height} ${p.path}: smallest ${Math.round(Math.min(...Object.values(headroom)))}px of ${HEADROOM}px wanted`)
      })
    }
  }
})

test.describe('every admin page is reachable through its hub link and tab, or its System link', () => {
  for (const h of HUBS) {
    for (const [label, href] of h.links) {
      test(`${h.name} -> ${label}`, async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 800 })
        await mockAdminApi(page, { short: true })
        await page.goto('/dashboard')

        const nav = page.locator('aside nav')
        const admin = nav.getByRole('button', { name: 'Admin', exact: true })
        const hubLink = nav.getByRole('link', { name: h.name, exact: true })
        await expect(admin).toHaveAttribute('aria-expanded', 'false')
        // Closed Admin hides the hub links with the rest.
        await expect(hubLink).toBeHidden()

        await admin.click()
        await expect(admin).toHaveAttribute('aria-expanded', 'true')
        await hubLink.click()
        // The hub link opens the hub's first tab; the others are one tab away.
        await expect(page).toHaveURL(new RegExp(`${h.links[0][1]}$`))
        const tabBar = page.getByRole('navigation', { name: `${h.name} pages` })
        if (href !== h.links[0][1]) await tabBar.getByRole('link', { name: label, exact: true }).click()

        await expect(page).toHaveURL(new RegExp(`${href}$`))
        await expect(tabBar.getByRole('link', { name: label, exact: true })).toHaveAttribute('aria-current', 'page')
        await expect(admin).toHaveAttribute('aria-expanded', 'true')
        // On a hub page System is closed, and the hub link is the current one.
        await expect(nav.getByRole('button', { name: 'System', exact: true })).toHaveAttribute('aria-expanded', 'false')
        await expect(hubLink).toHaveAttribute('aria-current', href === h.links[0][1] ? 'page' : 'true')
        for (const other of HUBS.filter((o) => o !== h)) {
          await expect(nav.getByRole('link', { name: other.name, exact: true })).not.toHaveAttribute('aria-current', /.*/)
        }
      })
    }
  }

  for (const [label, href] of SYSTEM.links) {
    test(`System -> ${label}`, async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 800 })
      await mockAdminApi(page, { short: true })
      await page.goto('/dashboard')

      const nav = page.locator('aside nav')
      const admin = nav.getByRole('button', { name: 'Admin', exact: true })
      const heading = nav.getByRole('button', { name: 'System', exact: true })
      await expect(admin).toHaveAttribute('aria-expanded', 'false')
      // Closed Admin hides System, and so its links.
      await expect(heading).toBeHidden()
      await expect(nav.getByRole('link', { name: label, exact: true })).toBeHidden()

      await admin.click()
      await expect(admin).toHaveAttribute('aria-expanded', 'true')
      await expect(heading).toHaveAttribute('aria-expanded', 'false')
      await expect(nav.getByRole('link', { name: label, exact: true })).toBeHidden()

      await heading.click()
      await expect(heading).toHaveAttribute('aria-expanded', 'true')
      await nav.getByRole('link', { name: label, exact: true }).click()

      await expect(page).toHaveURL(new RegExp(`${href}$`))
      await expect(admin).toHaveAttribute('aria-expanded', 'true')
      await expect(heading).toHaveAttribute('aria-expanded', 'true')
    })
  }
})

// Safari's own rule, which WebKit on macOS follows: Tab skips buttons (and,
// here, links) unless "full keyboard access" is on; Option-Tab is the key that
// visits every control. Elsewhere plain Tab does.
const tabKey = (browserName: string) => (browserName === 'webkit' && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab')

test.describe('the keyboard', () => {
  test('Tab reaches Admin, then the three hub links, then System; Enter and Space toggle them', async ({ page, browserName }) => {
    const tab = tabKey(browserName)
    await page.setViewportSize({ width: 1440, height: 800 })
    await mockAdminApi(page, { short: true })
    await page.goto('/dashboard')
    const nav = page.locator('aside nav')
    await expect(nav.getByRole('link', { name: 'Assigned to Me', exact: true })).toBeVisible()
    const admin = nav.getByRole('button', { name: 'Admin', exact: true })

    const focusedControl = () =>
      page.evaluate(() => (document.activeElement?.hasAttribute('aria-controls') ? document.activeElement.textContent?.trim() : null))

    // Closed, Admin is the only toggle in the tab order: the hub links and
    // System are hidden inside it.
    let first: string | null | undefined = null
    for (let i = 0; i < 40 && !first; i++) {
      await page.keyboard.press(tab)
      first = await focusedControl()
    }
    expect(first).toBe('Admin')
    await expect(admin).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(admin).toHaveAttribute('aria-expanded', 'true')

    // What Tab visits inside Admin, until it reaches System.
    const reached: string[] = []
    const inAdmin = () =>
      page.evaluate(() => {
        const el = document.activeElement
        return el && el.closest('aside nav') && el.tagName !== 'BODY' ? (el.textContent?.trim() ?? '') : ''
      })
    for (let i = 0; i < 10 && reached[reached.length - 1] !== 'System'; i++) {
      await page.keyboard.press(tab)
      reached.push(await inAdmin())
    }
    expect(reached).toEqual([...HUBS.map((h) => h.name), 'System'])

    // Focus is on System; Enter opens it and Space closes it.
    const system = nav.getByRole('button', { name: 'System', exact: true })
    await expect(system).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(system).toHaveAttribute('aria-expanded', 'true')
    await page.keyboard.press('Space')
    await expect(system).toHaveAttribute('aria-expanded', 'false')

    // And Space closes Admin itself.
    await admin.focus()
    await page.keyboard.press('Space')
    await expect(admin).toHaveAttribute('aria-expanded', 'false')
  })
})

test.describe('staff and requesters have no Admin menu and no Audit Log', () => {
  for (const [who, me] of [['staff', ME_STAFF], ['requester', ME_REPORTER]] as const) {
    test(who, async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 800 })
      await mockApi(page, { me })
      await page.goto('/dashboard')
      const nav = page.locator('aside nav')
      // Staff see the Tickets views (#676); a requester keeps the one link.
      if (who === 'staff') await expect(nav.getByRole('link', { name: 'Assigned to Me', exact: true })).toBeVisible()
      else await expect(nav.getByRole('link', { name: 'Tickets', exact: true })).toBeVisible()
      await expect(nav.getByRole('link')).toHaveText(
        who === 'staff' ? ['Dashboard', 'Assigned to Me', "My Group's Tickets", 'Search', 'Reports'] : ['Dashboard', 'Tickets'],
      )
      await expect(nav.getByRole('button')).toHaveCount(0)
      await expect(nav.getByRole('link', { name: 'Audit Log' })).toHaveCount(0)

      // The route turns them away as it does the other admin pages.
      await page.goto('/admin/audit')
      await expect(page).toHaveURL(/\/dashboard$/)
    })
  }
})

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('the drawer holds Admin, the three hub links and System, their rows are 44px, and choosing a page closes it', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/dashboard')
    await page.getByRole('button', { name: 'Open navigation menu' }).click()

    const drawer = page.getByRole('dialog')
    const admin = drawer.getByRole('button', { name: 'Admin', exact: true })
    await expect(admin).toBeVisible()
    expect((await admin.boundingBox())!.height, 'Admin is shorter than 44px').toBeGreaterThanOrEqual(44)
    await admin.click()
    for (const h of HUBS) {
      const l = drawer.getByRole('link', { name: h.name, exact: true })
      await expect(l).toBeVisible()
      expect((await l.boundingBox())!.height, `${h.name} is shorter than 44px`).toBeGreaterThanOrEqual(44)
    }
    for (const name of ['Dashboard', 'Reports', 'Your account']) {
      const l = drawer.getByRole('link', { name, exact: true })
      expect((await l.boundingBox())!.height, `${name} is shorter than 44px`).toBeGreaterThanOrEqual(44)
    }
    const system = drawer.getByRole('button', { name: 'System', exact: true })
    await expect(system).toBeVisible()
    expect((await system.boundingBox())!.height, 'System is shorter than 44px').toBeGreaterThanOrEqual(44)

    // The hub link closes the drawer and opens the hub's first tab; the other
    // tabs are on the page, so the drawer is not needed to move within the hub.
    await drawer.getByRole('link', { name: 'Integrations', exact: true }).click()
    await expect(page).toHaveURL(/\/admin\/api-keys$/)
    await expect(page.getByRole('dialog')).toBeHidden()
    await page.getByRole('navigation', { name: 'Integrations pages' }).getByRole('link', { name: 'Webhooks', exact: true }).click()
    await expect(page).toHaveURL(/\/admin\/webhooks$/)

    // The next time the drawer opens, Admin is already open, System is not, and
    // Integrations is the current link.
    await page.getByRole('button', { name: 'Open navigation menu' }).click()
    const again = page.getByRole('dialog')
    await expect(again.getByRole('button', { name: 'Admin', exact: true })).toHaveAttribute('aria-expanded', 'true')
    await expect(again.getByRole('button', { name: 'System', exact: true })).toHaveAttribute('aria-expanded', 'false')
    await expect(again.getByRole('link', { name: 'Integrations', exact: true })).toHaveAttribute('aria-current', 'true')
  })

  // The URL changes before the next page has loaded, so the menu button that
  // can be tapped then belongs to the page being left. Holding the page's chunk
  // makes that window as long as the test needs.
  test('a drawer opened while the next page is loading stays open when it arrives, and Back closes it', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    let release = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    await page.route(/\/assets\/WebhooksPage-[^/]*\.js$/, async (route) => {
      await held
      await route.continue()
    })
    await page.goto('/admin/api-keys')
    await page.getByRole('navigation', { name: 'Integrations pages' }).getByRole('link', { name: 'Webhooks', exact: true }).click()
    await expect(page).toHaveURL(/\/admin\/webhooks$/)
    await page.getByRole('button', { name: 'Open navigation menu' }).click()
    await expect(page.getByRole('dialog')).toBeVisible()

    release()
    // The page behind the drawer is hidden from the accessibility tree, hence
    // includeHidden: this is how we know the new page has replaced the old one.
    await expect(page.getByRole('heading', { name: 'Webhooks', exact: true, includeHidden: true })).toBeVisible()
    await expect(page.getByRole('dialog')).toBeVisible()

    await page.goBack()
    await expect(page).toHaveURL(/\/admin\/api-keys$/)
    await expect(page.getByRole('dialog')).toBeHidden()
  })

  // "/" redirects to the dashboard. After any redirect the router no longer emits
  // onBeforeNavigate, so whatever closes the drawer must not depend on it.
  test('after a redirect, Back still closes the drawer', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/')
    await expect(page).toHaveURL(/\/dashboard$/)
    await page.getByRole('button', { name: 'Open navigation menu' }).click()
    const drawer = page.getByRole('dialog')
    await drawer.getByRole('button', { name: 'Admin', exact: true }).click()
    await drawer.getByRole('link', { name: 'Integrations', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'API Keys', exact: true, level: 1 })).toBeVisible()

    await page.getByRole('button', { name: 'Open navigation menu' }).click()
    await expect(drawer).toBeVisible()
    await page.goBack()
    await expect(page).toHaveURL(/\/dashboard$/)
    await expect(drawer).toBeHidden()
  })

  test('a System link in the drawer is 24px or taller, and choosing it closes the drawer', async ({ page }) => {
    await mockAdminApi(page, { short: true })
    await page.goto('/dashboard')
    await page.getByRole('button', { name: 'Open navigation menu' }).click()
    const drawer = page.getByRole('dialog')
    await drawer.getByRole('button', { name: 'Admin', exact: true }).click()
    await drawer.getByRole('button', { name: 'System', exact: true }).click()
    const privacy = drawer.getByRole('link', { name: 'Privacy', exact: true })
    expect((await privacy.boundingBox())!.height, 'a System link is shorter than 24px').toBeGreaterThanOrEqual(24)
    await privacy.click()
    await expect(page).toHaveURL(/\/admin\/settings\/privacy$/)
    await expect(page.getByRole('dialog')).toBeHidden()
  })
})
