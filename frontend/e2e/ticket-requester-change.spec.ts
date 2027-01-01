import AxeBuilder from '@axe-core/playwright'
import { test, expect, type Locator, type Page } from '@playwright/test'
import { mockApi, LINKED_TICKET, TICKET_DETAIL } from './mock'

// #857: staff and administrators change a ticket's requester from the Requester
// line on the ticket page. The server is mocked (what is checked here is the
// dialog's behaviour, its layout and its keyboard use); the rules for who may be
// named are the server's, and are tested against Postgres.

const T = TICKET_DETAIL.id
const ADA = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }
const MORGAN = { id: 'u-morgan', name: 'Morgan Diaz', email: 'morgan.diaz@example.com' }

// The lookup behind the picker's search, the ticket read, and the change. The
// change answers the bare ticket, as the server does, and the next read of the
// ticket names the new requester, so the page shows the refresh. With
// goneAfterChange the next read is a 404: the caller can no longer see it.
async function mockChange(page: Page, opts: { goneAfterChange?: boolean } = {}) {
  // The ids the ticket carries, as the staff read of the ticket does.
  let ids: { reporter_user_id?: string; guest_email?: string } = { reporter_user_id: MORGAN.id }
  // The server moves updated_at on every real change, and only then.
  let updatedAt = TICKET_DETAIL.updated_at
  let requester: { name: string; email: string } | null = MORGAN
  let gone = false
  const bodies: unknown[] = []
  await page.route('**/api/v1/users/lookup**', (route) => route.fulfill({ json: [ADA] }))
  await page.route(`**/api/v1/tickets/${T}`, (route) => {
    if (gone) return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'not found' } } })
    return route.fulfill({ json: { ...TICKET_DETAIL, ...ids, updated_at: updatedAt, requester } })
  })
  await page.route(`**/api/v1/tickets/${T}/requester`, async (route) => {
    const body = route.request().postDataJSON()
    bodies.push(body)
    if ('reporter_user_id' in body) {
      requester = { name: ADA.display_name, email: ADA.email }
      ids = { reporter_user_id: ADA.id }
    } else {
      requester = { name: body.guest_name, email: body.reporter_email }
      ids = { guest_email: body.reporter_email }
    }
    updatedAt = '2026-12-17T12:00:00Z'
    if (opts.goneAfterChange) gone = true
    // The bare ticket, as the server answers the change: the ids, no requester.
    await route.fulfill({ json: { ...TICKET_DETAIL, ...ids, updated_at: updatedAt } })
  })
  return bodies
}

async function openChange(page: Page) {
  await page.goto(`/tickets/${T}`)
  await page.getByRole('button', { name: 'Change requester' }).click()
  await expect(page.getByRole('dialog', { name: 'Change requester' })).toBeVisible()
}

// Moves focus with real Tab presses until the element has it. The count is
// bounded, so a control that cannot be reached by keyboard fails the test.
async function tabTo(page: Page, target: Locator, max = 40) {
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement)) return
    await page.keyboard.press('Tab')
  }
  await expect(target).toBeFocused()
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

  test('to an account: the picked user is sent, the page refreshes to show them, and the change is announced', async ({ page }) => {
    await mockApi(page)
    const bodies = await mockChange(page)
    await openChange(page)
    await expect(page.getByTestId('requester-line')).toContainText('Morgan Diaz')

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
    await expect(page.getByTestId('requester-line')).toContainText('Ada Lovelace')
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
    await expect(page.getByTestId('requester-line')).toContainText('Ann Lee')
    expect(bodies).toEqual([{ reporter_email: 'ann.lee@example.com', guest_name: 'Ann Lee' }])
  })

  test('with email on, the box is offered unticked, and a ticked change asks the server to mail the new requester', async ({ page }) => {
    await mockApi(page)
    await page.route('**/api/v1/site', (route) =>
      route.fulfill({ json: { name: 'Go Help Desk', logo_url: '', version: '1.3.0', email_enabled: true, guest_submission_enabled: true } }),
    )
    const bodies = await mockChange(page)
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    const box = dialog.getByRole('checkbox', { name: 'Notify the new requester' })
    await expect(box).not.toBeChecked()
    await expect(dialog.getByText('The new requester is emailed only if you tick the box.')).toBeVisible()
    await dialog.getByRole('radio', { name: 'Another user' }).check()
    await dialog.getByLabel('Search users').fill('ada')
    await dialog.getByRole('button', { name: /Ada Lovelace/ }).click()
    await box.check()
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()

    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(bodies).toEqual([{ reporter_user_id: ADA.id, notify_new_requester: true }])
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

  test('the dialog with the notify box shown has no accessibility violations', async ({ page }) => {
    await mockApi(page)
    await page.route('**/api/v1/site', (route) =>
      route.fulfill({ json: { name: 'Go Help Desk', logo_url: '', version: '1.3.0', email_enabled: true, guest_submission_enabled: true } }),
    )
    await openChange(page)
    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await expect(dialog.getByRole('checkbox', { name: 'Notify the new requester' })).toBeVisible()

    const { violations } = await new AxeBuilder({ page })
      .include('[role="dialog"]')
      .withTags(['wcag2a', 'wcag2aa'])
      .analyze()
    expect(violations.map((v) => `${v.id}: ${v.help}`)).toEqual([])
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

  // WebKit (Safari) does not put buttons in the Tab order unless the user turns
  // that on, so the real-key walk is Chromium's. The dialog's focus handling is
  // the same code in both engines, and the other tests run in both.
  test('keyboard only, with real keys: Tab to Change, Enter, Tab to the search, type, Tab to the match, Enter, Tab to the confirm, Enter; focus returns to Change', async ({ page, browserName }) => {
    test.skip(browserName === 'webkit', 'Safari does not Tab to buttons by default; the walk runs on Chromium')
    await mockApi(page)
    const bodies = await mockChange(page)
    await page.goto(`/tickets/${T}`)

    const change = page.getByRole('button', { name: 'Change requester' })
    await tabTo(page, change)
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await expect(dialog).toBeVisible()

    // "Another user" is the checked choice and the first tab stop in the dialog.
    await tabTo(page, dialog.getByLabel('Search users'))
    await page.keyboard.type('ada')
    const hit = dialog.getByRole('button', { name: /Ada Lovelace/ })
    await hit.waitFor()
    await tabTo(page, hit)
    await page.keyboard.press('Enter')
    await expect(dialog.getByText('New requester:')).toBeVisible()

    const confirm = dialog.getByRole('button', { name: 'Change requester', exact: true })
    await tabTo(page, confirm)
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(change).toBeFocused()
    expect(bodies).toEqual([{ reporter_user_id: ADA.id }])
  })

  // The ticket can no longer be read by this person (scoped staff who reported
  // it). The page says so in place of "Ticket not found.", and the notice has focus.
  test('a change that takes the ticket out of the caller\'s reach says so on the page', async ({ page }) => {
    await mockApi(page)
    await mockChange(page, { goneAfterChange: true })
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await dialog.getByRole('radio', { name: 'Email address' }).check()
    await dialog.getByLabel('Requester email').fill('ann.lee@example.com')
    await dialog.getByLabel('Requester name (required)').fill('Ann Lee')
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()

    const notice = page.getByText('The requester was changed. You can no longer open this ticket.')
    await expect(notice).toBeFocused()
    await expect(page.getByText('Ticket not found.')).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Back to the ticket list' })).toHaveAttribute('href', '/tickets')
  })

  // The page instance is reused when only the ticket changes, so Back to another
  // ticket must show that ticket, not the notice for this one.
  test('the notice does not follow Back to another ticket', async ({ page }) => {
    await mockApi(page)
    await mockChange(page, { goneAfterChange: true })
    await page.goto(`/tickets/${LINKED_TICKET.id}`)
    await expect(page.getByRole('heading', { level: 1 })).toContainText(LINKED_TICKET.subject.slice(0, 10))
    // Same page instance, now on the ticket that will be changed (in-app navigation).
    await page.evaluate((t) => { history.pushState({}, '', `/tickets/${t}`); dispatchEvent(new PopStateEvent('popstate')) }, T)
    await openChange(page)

    const dialog = page.getByRole('dialog', { name: 'Change requester' })
    await dialog.getByRole('radio', { name: 'Email address' }).check()
    await dialog.getByLabel('Requester email').fill('ann.lee@example.com')
    await dialog.getByLabel('Requester name (required)').fill('Ann Lee')
    await dialog.getByRole('button', { name: 'Change requester', exact: true }).click()
    await expect(page.getByText('You can no longer open this ticket.')).toBeVisible()

    await page.goBack()
    await expect(page).toHaveURL(new RegExp(`/tickets/${LINKED_TICKET.id}$`))
    await expect(page.getByRole('heading', { level: 1 })).toContainText(LINKED_TICKET.subject.slice(0, 10))
    await expect(page.getByText('You can no longer open this ticket.')).toHaveCount(0)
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
