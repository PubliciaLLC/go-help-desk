import { test, expect, type Page, type Route } from '@playwright/test'
import { CATEGORIES, mockApi, ME_REPORTER, ME_STAFF, TICKETS, TICKET_DETAIL } from './mock'

// WP-27 (design §8 WP 18): copy recipients end to end, in the browser. The
// server is mocked, so what is checked here is what the page does with each
// answer: the staff add form (the "Can reply" box starts unticked), a copy's own
// link (the notice, a reply by the link, Remove me), a copy with no account
// who signs up (the old link leads to the ticket, and "Copied to me" lists it),
// copy recipients without the public form (the form is refused, a link works),
// a restricted session on /g, and the marker a staff member copied outside
// their scope sees. The rules (who may be copied, mail, budgets, the 404s) are
// the server's and are tested against Postgres in the Go suite.

const T = TICKET_DETAIL.id
const TOKEN = 'e2e-copy-token'
const OLD_TOKEN = 'e2e-old-copy-token'

interface CopyRow {
  id: string
  email: string
  added_by?: string
  self?: boolean
  access?: string
}

const ok = (route: Route, body: unknown, status = 200) => route.fulfill({ status, json: body })

// Every API path answers the empty list unless a test names it: a visitor has
// no session, so /me is not answered with a user.
async function catchAll(page: Page) {
  await page.route('**/api/v1/**', (route) => ok(route, []))
  await page.route('**/api/v1/categories', (route) => ok(route, CATEGORIES))
}

async function siteWith(page: Page, cfg: Record<string, unknown>) {
  await page.route('**/api/v1/site', (route) =>
    ok(route, { name: 'Go Help Desk', logo_url: '', version: '1.3.0', ...cfg }),
  )
}

// The staff ticket's copy list, which the test can add to. Every POST is kept,
// so the test can check the body the page sent.
async function mockStaffCopies(page: Page) {
  let rows: CopyRow[] = []
  const posts: unknown[] = []
  await page.route(`**/api/v1/tickets/${T}/ccs`, async (route) => {
    const req = route.request()
    if (req.method() === 'POST') {
      const body = req.postDataJSON() as { emails: string[]; can_reply?: boolean }
      posts.push(body)
      rows = [
        ...rows,
        {
          id: `cc-${rows.length + 1}`,
          email: body.emails[0],
          added_by: 'staff',
          access: body.can_reply ? 'reply' : 'read',
        },
      ]
      await ok(route, { ccs: rows, total: rows.length }, 201)
      return
    }
    await ok(route, { ccs: rows, total: rows.length })
  })
  return { posts }
}

// The guest side of a copy's link: the ticket, the copy list the link sees, and
// the two writes the page can make (a reply, Remove me). Anything else is the
// empty answer every unknown path gets.
async function mockGuestLink(page: Page, ccs: CopyRow[], opts: { ticketStatus?: number } = {}) {
  const writes: { method: string; path: string; body: unknown }[] = []
  await page.route('**/api/v1/guest/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path === '/api/v1/guest/ticket') {
      if (opts.ticketStatus) return ok(route, { error: { code: 'not_found', message: 'gone' } }, opts.ticketStatus)
      return ok(route, {
        tracking_number: 'GHD-2026-000001',
        subject: 'Printer on fire, second floor',
        description: 'Smoke coming from the tray.',
        status: 'In Progress',
        created_at: '2026-09-20T10:00:00Z',
        updated_at: '2026-09-20T10:00:00Z',
        replies: [],
      })
    }
    if (path === '/api/v1/guest/ccs') return ok(route, { ccs, total: ccs.length })
    if (path === '/api/v1/guest/replies' && req.method() === 'POST') {
      const body = req.postDataJSON()
      writes.push({ method: 'POST', path, body })
      return ok(route, { id: 'r-1', body: body.body, body_format: 'markdown', from_you: true, created_at: '2026-09-20T11:00:00Z' }, 201)
    }
    if (req.method() === 'DELETE') {
      writes.push({ method: 'DELETE', path, body: null })
      return route.fulfill({ status: 204, body: '' })
    }
    return ok(route, [])
  })
  return { writes }
}

test.describe('copy recipients', () => {
  test('staff copy someone: the Can reply box starts unticked, and the copy is listed', async ({ page }) => {
    await mockApi(page)
    await siteWith(page, { ticket_cc_enabled: true, guest_cc_enabled: true })
    const { posts } = await mockStaffCopies(page)
    await page.goto(`/tickets/${T}`)

    const form = page.locator('form').filter({ has: page.getByLabel('Add an email address') })
    await form.getByLabel('Add an email address').fill('pat@example.com')
    const box = form.getByRole('checkbox', { name: 'Can reply' })
    await expect(box).not.toBeChecked()
    await form.getByRole('button', { name: 'Add', exact: true }).click()

    await expect(page.getByRole('button', { name: 'Remove pat@example.com' })).toBeVisible()
    expect(posts).toEqual([{ emails: ['pat@example.com'], can_reply: false }])

    // Ticked, the box is sent with the add: a reply and attachments by link.
    await form.getByLabel('Add an email address').fill('sue@example.com')
    await form.getByRole('checkbox', { name: 'Can reply' }).check()
    await form.getByRole('button', { name: 'Add', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Remove sue@example.com' })).toBeVisible()
    expect(posts[1]).toEqual({ emails: ['sue@example.com'], can_reply: true })
  })

  test("a copy's own link: the notice, a reply by the link, and Remove me asks first", async ({ page }) => {
    const { writes } = await mockGuestLink(page, [{ id: 'cc-1', email: 'pat@example.com', self: true, access: 'reply' }])
    await page.goto(`/g#${TOKEN}`)

    await expect(page.getByRole('heading', { name: 'You were copied on this ticket' })).toBeVisible()
    const reply = page.getByRole('textbox', { name: 'Add a reply' })
    await expect(reply).toBeVisible()
    // The rich editor takes keystrokes, not fill(). Wait for the whole line to
    // be in it before sending: the send button turns on at the first letter.
    await reply.click()
    await reply.pressSequentially('Still jammed after the reset')
    await expect(reply).toContainText('Still jammed after the reset')
    const send = page.getByRole('button', { name: 'Send reply' })
    await expect(send).toBeEnabled()
    await send.click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({ body: 'Still jammed after the reset' })

    await page.getByRole('button', { name: 'Remove me' }).click()
    await expect(page.getByRole('button', { name: 'Yes, remove me' })).toBeVisible()
    expect(writes).toHaveLength(1)
    await page.getByRole('button', { name: 'Yes, remove me' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'You have been removed' })).toBeVisible()
    expect(writes.at(-1)?.method).toBe('DELETE')
  })

  test('a read-only copy has no reply box and no Add files', async ({ page }) => {
    await mockGuestLink(page, [{ id: 'cc-1', email: 'pat@example.com', self: true, access: 'read' }])
    await page.goto(`/g#${TOKEN}`)

    await expect(page.getByRole('button', { name: 'Remove me' })).toBeVisible()
    await expect(page.getByRole('textbox', { name: 'Add a reply' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Send reply' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Add files' })).toHaveCount(0)
    await expect(page.getByText('You can read this ticket.')).toBeVisible()
  })

  test('a restricted session on /g: the copy link still opens, and the page stays on /g', async ({ page }) => {
    // A signed-in browser whose session must still finish the cleanup screen.
    await catchAll(page)
    await page.route('**/api/v1/me', (route) => ok(route, { ...ME_REPORTER, mfa_cleanup_required: true }))
    await mockGuestLink(page, [{ id: 'cc-1', email: 'pat@example.com', self: true, access: 'reply' }])
    await page.goto(`/g#${TOKEN}`)

    await expect(page.getByRole('heading', { name: 'You were copied on this ticket' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Remove me' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/g')
  })

  test('an old copy link, once signed up, leads to the ticket, and Copied to me lists it', async ({ page }) => {
    // The address was copied before it had an account. Signing up converted the
    // copy, so the old link now answers nothing for a guest. The signed-in
    // browser trades it at POST /me/cc-link for the ticket it opens.
    await mockApi(page, { me: ME_REPORTER })
    await siteWith(page, { ticket_cc_enabled: true, guest_cc_enabled: true })
    await mockGuestLink(page, [])
    const redeemed: unknown[] = []
    await page.route('**/api/v1/me/cc-link', async (route) => {
      redeemed.push(route.request().postDataJSON())
      await ok(route, { ticket_id: T })
    })
    const copied = { ...TICKETS[0], id: 'tk-9', subject: 'Copied printer ticket' }
    const relations: string[] = []
    // The list's query string rides on the path, so match on the pathname.
    await page.route((url) => url.pathname === '/api/v1/tickets', (route) => {
      const rel = new URL(route.request().url()).searchParams.get('relation') ?? 'mine'
      relations.push(rel)
      return ok(route, rel === 'cc' ? [copied] : TICKETS)
    })

    // The sign-in round trip keeps the old token in this tab and comes back to
    // /g with no token in the address bar; the page redeems the kept token.
    await page.addInitScript(
      ({ key, token }) => {
        if (sessionStorage.getItem('e2e-seeded') === null) {
          sessionStorage.setItem('e2e-seeded', '1')
          sessionStorage.setItem(key, token)
        }
      },
      { key: 'ghd:cc-link', token: OLD_TOKEN },
    )
    await page.goto('/g')
    await expect.poll(() => redeemed.length).toBe(1)
    expect(redeemed[0]).toEqual({ token: OLD_TOKEN })
    await expect(page).toHaveURL(new RegExp(`/tickets/${T}$`))

    await page.goto('/tickets')
    await page.getByRole('radio', { name: 'Copied to me' }).click()
    await expect(page.getByRole('link', { name: 'Copied printer ticket' })).toBeVisible()
    await expect(page.getByRole('link', { name: TICKETS[0].subject })).toHaveCount(0)
    expect(relations).toContain('cc')
  })

  test('copy recipients without the public form: the form is refused, and a copy link still works', async ({ page }) => {
    await catchAll(page)
    await siteWith(page, { guest_submission_enabled: false, guest_cc_enabled: true, ticket_cc_enabled: true })
    const attempts: number[] = []
    await page.route('**/api/v1/guest/tickets', (route) => {
      attempts.push(1)
      return ok(route, { error: { code: 'not_found', message: 'Not found' } }, 404)
    })

    await page.goto('/submit')
    await page.getByLabel('Subject').fill('Printer on fire')
    await page.getByRole('textbox', { name: 'Description *' }).fill('It stopped working')
    await page.getByLabel('Category').selectOption('cat-1')
    await page.getByLabel('Name').fill('Pat Copy')
    await page.getByLabel('Email').fill('pat@example.com')
    await page.getByRole('button', { name: 'Submit request' }).click()

    await expect.poll(() => attempts.length).toBe(1)
    await expect(page.getByText('Ticket submitted')).toHaveCount(0)

    await mockGuestLink(page, [{ id: 'cc-1', email: 'pat@example.com', self: true, access: 'reply' }])
    await page.goto(`/g#${TOKEN}`)
    await expect(page.getByRole('heading', { name: 'You were copied on this ticket' })).toBeVisible()
  })

  test('a staff member copied outside their scope sees the copy marker, and no staff controls', async ({ page }) => {
    await mockApi(page, { me: ME_STAFF })
    await siteWith(page, { ticket_cc_enabled: true, guest_cc_enabled: true })
    await page.route(`**/api/v1/tickets/${T}/ccs`, (route) =>
      ok(route, { ccs: [{ id: 'cc-self', email: ME_STAFF.email, self: true, access: 'reply' }], total: 1 }),
    )
    await page.goto(`/tickets/${T}`)

    await expect(page.getByText('You were copied on this ticket')).toBeVisible()
    await expect(page.getByRole('combobox', { name: 'Ticket status' })).toHaveCount(0)
    await expect(page.getByText('Add work log entry')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Send reply' })).toBeVisible()
  })
})
