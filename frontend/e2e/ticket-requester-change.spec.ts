import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Page } from '@playwright/test'
import { mockApi, TICKET_DETAIL } from './mock'

// #857: staff and administrators change a ticket's requester from the Requester
// line on the ticket page. The server is mocked (what is checked here is the
// dialog's behaviour, its layout and its keyboard use); the rules for who may be
// named are the server's, and are tested against Postgres.

const T = TICKET_DETAIL.id
const ADA = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }

// The lookup behind the picker's search, and the change itself. Returns the
// bodies the page sent, so a test can say what was asked for.
async function mockChange(page: Page) {
  const bodies: unknown[] = []
  await page.route('**/api/v1/users/lookup**', (route) => route.fulfill({ json: [ADA] }))
  await page.route(`**/api/v1/tickets/${T}/requester`, async (route) => {
    const body = route.request().postDataJSON()
    bodies.push(body)
    const named = 'reporter_user_id' in body ? ADA.display_name : body.guest_name
    await route.fulfill({
      json: {
        ...TICKET_DETAIL,
        requester: { name: named, email: 'ada@example.com' },
      },
    })
  })
  return bodies
}

async function openChange(page: Page) {
  await page.goto(`/tickets/${T}`)
  await page.getByRole('button', { name: 'Change requester' }).click()
  await expect(page.getByRole('dialog', { name: 'Change requester' })).toBeVisible()
}

async function noHorizontalScroll(page: Page, width: number) {
  const m = await page.evaluate(() => {
    const main = document.querySelector('main')!
    return { sw: main.scrollWidth, cw: main.clientWidth, dw: document.documentElement.scrollWidth }
  })
  expect(m.sw, `main is wider than its own box at ${width}px`).toBeLessThanOrEqual(m.cw)
  expect(m.dw, `the document is wider than ${width}px`).toBeLessThanOrEqual(width)
}

test.describe('change the requester', () => {
  test.use({ viewport: { width: 1280, height: 900 } })

  test('to an account: the picked user is sent, and the page says so', async ({ page }) => {
    await mockApi(page)
    const bodies = await mockChange(page)
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await dialog.getByRole('radio', { name: 'Another user' }).check()
    await dialog.getByLabel('Search users').fill('ada')
    await dialog.getByRole('button', { name: /Ada Lovelace/ }).click()
    await expect(dialog.getByText('New requester:')).toBeVisible()
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()

    await expect(page.getByRole('dialog')).toHaveCount(0)
    // The control's own region (a span, inside the Requester line). The followers
    // panel has a polite region of its own, so the tag is part of the selector.
    await expect(page.locator('span[role="status"][aria-live="polite"]')).toHaveText('Requester changed to Ada Lovelace.')
    expect(bodies).toEqual([{ reporter_user_id: ADA.id }])
  })

  test('to an address: the name is sent with it, and nobody is mailed', async ({ page }) => {
    await mockApi(page)
    const bodies = await mockChange(page)
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await expect(dialog.getByText('Nobody is emailed.')).toBeVisible()
    await dialog.getByRole('radio', { name: 'Email address' }).check()
    await dialog.getByLabel('Requester email').fill('ann.lee@example.com')
    await dialog.getByLabel('Requester name (required)').fill('Ann Lee')
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()

    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(bodies).toEqual([{ reporter_email: 'ann.lee@example.com', guest_name: 'Ann Lee' }])
  })

  test('a refusal is shown in the dialog, which stays open', async ({ page }) => {
    await mockApi(page)
    await page.route(`**/api/v1/tickets/${T}/requester`, (route) =>
      route.fulfill({
        status: 429,
        headers: { 'Retry-After': '1800' },
        json: { error: { code: 'rate_limited', message: 'too many tickets filed with reporter_email; please wait and try again' } },
      }),
    )
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await dialog.getByRole('radio', { name: 'Email address' }).check()
    await dialog.getByLabel('Requester email').fill('ann.lee@example.com')
    await dialog.getByLabel('Requester name (required)').fill('Ann Lee')
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()

    await expect(dialog.getByRole('alert')).toHaveText('too many tickets filed with reporter_email; please wait and try again')
    await expect(dialog).toBeVisible()
  })

  test('the dialog has no accessibility violations', async ({ page }) => {
    await mockApi(page)
    await openChange(page)

    const { violations } = await new AxeBuilder({ page })
      .include('[role="dialog"]')
      .withTags(['wcag2a', 'wcag2aa'])
      .analyze()
    expect(violations.map((v) => `${v.id}: ${v.help}`)).toEqual([])
  })

  test('keyboard only: Change, pick, change, and focus returns to Change', async ({ page }) => {
    await mockApi(page)
    const bodies = await mockChange(page)
    await page.goto(`/tickets/${T}`)

    const change = page.getByRole('button', { name: 'Change requester' })
    await change.focus()
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await expect(dialog).toBeVisible()

    // Focus is inside the dialog when it opens. Where the first Tab lands differs
    // by engine (WebKit does not stop on every radio), so the choice is reached
    // by focus, and the rest of the flow is by keyboard: Tab leaves the radio
    // group for the search box.
    await expect(dialog).toBeVisible()
    const inside = await page.evaluate(() => document.querySelector('[role="dialog"]')?.contains(document.activeElement) ?? false)
    expect(inside, 'focus is inside the dialog when it opens').toBe(true)
    await dialog.getByRole('radio', { name: 'Another user' }).focus()
    await page.keyboard.press('Tab')
    await expect(dialog.getByLabel('Search users')).toBeFocused()
    await page.keyboard.type('ada')
    await dialog.getByRole('button', { name: /Ada Lovelace/ }).focus()
    await page.keyboard.press('Enter')

    await dialog.getByRole('button', { name: 'Change requester', exact: true }).focus()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(change).toBeFocused()
    expect(bodies).toEqual([{ reporter_user_id: ADA.id }])
  })
})

// On a phone the Change button and the three radio choices are 44px, the size a
// finger can hit (the compact size is for a mouse).
test.describe('change the requester on a touch screen', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('the Change button and the radio choices are at least 44px tall', async ({ page }) => {
    await mockApi(page)
    await openChange(page)
    expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    const controls = [
      dialog.getByRole('radio', { name: 'Me' }).locator('xpath=..'),
      dialog.getByRole('radio', { name: 'Another user' }).locator('xpath=..'),
      dialog.getByRole('radio', { name: 'Email address' }).locator('xpath=..'),
    ]
    for (const c of controls) {
      const box = (await c.boundingBox())!
      expect(box.height, await c.innerHTML()).toBeGreaterThanOrEqual(44)
    }
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    const change = page.getByRole('button', { name: 'Change requester' })
    const box = (await change.boundingBox())!
    expect(box.height).toBeGreaterThanOrEqual(44)
    expect(box.width).toBeGreaterThanOrEqual(44)
    await noHorizontalScroll(page, 390)
  })
})
