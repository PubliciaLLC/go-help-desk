import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi, ME_ADMIN } from './mock'

// #885: System -> Authentication is six tabs, one address each. At 320 px every
// tab opens by a click with one h1 and no sideways scroll; the keyboard reaches
// and opens a tab; a tab with unsaved text asks before another one opens; and
// axe finds nothing on any tab in either theme. Everything the server says is
// mocked (mockAdminApi).

const TABS = [
  ['General', '/admin/settings/authentication'],
  ['SAML', '/admin/settings/authentication/saml'],
  ['OIDC', '/admin/settings/authentication/oidc'],
  ['API', '/admin/settings/authentication/api'],
  ['AI / MCP', '/admin/settings/authentication/mcp'],
  ['Connected Apps', '/admin/settings/authentication/connected-apps'],
] as const

test.use({ viewport: { width: 320, height: 800 }, colorScheme: 'light' })

// The same rules as axe-theme.spec.ts, which is the repo's axe gate.
const RULES = [
  'color-contrast',
  'label',
  'button-name',
  'link-name',
  'select-name',
  'aria-allowed-attr',
  'aria-allowed-role',
  'aria-command-name',
  'aria-dialog-name',
  'aria-hidden-body',
  'aria-hidden-focus',
  'aria-input-field-name',
  'aria-meter-name',
  'aria-progressbar-name',
  'aria-prohibited-attr',
  'aria-required-attr',
  'aria-required-children',
  'aria-required-parent',
  'aria-roledescription',
  'aria-roles',
  'aria-text',
  'aria-toggle-field-name',
  'aria-tooltip-name',
  'aria-treeitem-name',
  'aria-valid-attr',
  'aria-valid-attr-value',
]

const nav = (page: Page) => page.getByRole('navigation', { name: 'Authentication sections' })
const tab = (page: Page, label: string) => nav(page).getByRole('link', { name: label, exact: true })

async function noHorizontalScroll(page: Page) {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(wide, 'the page scrolls sideways at 320px').toBeLessThanOrEqual(0)
}

test('each tab opens by a click, with one h1, the tab bar and no sideways scroll', async ({ page }) => {
  // Six page loads at 320 px: longer than the default 30 s.
  test.setTimeout(120_000)
  await mockAdminApi(page)
  await page.goto('/admin/settings/authentication')
  await expect(nav(page).getByRole('link')).toHaveCount(TABS.length)
  for (const [label, path] of TABS) {
    await tab(page, label).click()
    await expect(page).toHaveURL(new RegExp(`${path}$`))
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Authentication')
    await expect(tab(page, label)).toHaveAttribute('aria-current', 'page')
    await noHorizontalScroll(page)
  }
})

// WebKit on macOS does not move focus between links with Tab; Alt+Tab does
// (the same rule as admin-hubs.spec.ts).
const tabKey = (browserName: string) => (browserName === 'webkit' && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab')

test('the keyboard reaches the next tab and opens it', async ({ page, browserName }) => {
  await mockAdminApi(page)
  await page.goto('/admin/settings/authentication')
  await tab(page, 'General').focus()
  await page.keyboard.press(tabKey(browserName))
  await expect(tab(page, 'SAML')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/saml$/)
})

test('a tab with unsaved text asks before another tab opens, and Stay keeps the text', async ({ page }) => {
  await mockAdminApi(page)
  await page.goto('/admin/settings/authentication/saml')
  await page.getByLabel('IdP metadata URL').fill('https://idp.example.com/other')
  await tab(page, 'OIDC').click()
  const dialog = page.getByRole('dialog', { name: 'Leave without saving?' })
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'Stay' }).click()
  await expect(page).toHaveURL(/\/saml$/)
  await expect(page.getByLabel('IdP metadata URL')).toHaveValue('https://idp.example.com/other')
})

for (const theme of ['light', 'dark'] as const) {
  test.describe(`axe, ${theme} theme`, () => {
    for (const [label, path] of TABS) {
      test(`${label} (${path}) has no violations`, async ({ page }) => {
        await mockAdminApi(page)
        // The user's theme is what the app shows; the page is checked in it.
        await page.route('**/api/v1/me', (route) =>
          route.request().method() === 'GET' ? route.fulfill({ json: { ...ME_ADMIN, theme } }) : route.fallback(),
        )
        await page.goto(path)
        await page.waitForLoadState('networkidle')
        expect(await page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark')
        const { violations } = await new AxeBuilder({ page }).withRules(RULES).analyze()
        expect(violations.map((v) => `${v.id} ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      })
    }
  })
}
