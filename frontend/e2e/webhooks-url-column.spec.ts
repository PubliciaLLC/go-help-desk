import { test, expect } from '@playwright/test'
import { mockAdminApi } from './mock'

// The Webhooks table: with break-all on the URL cell and auto table layout, the
// column's smallest width is one character, so the other columns took the room
// and a URL wrapped a few letters per line (shot 18). The URL keeps a readable
// width, and the table still fits its box at 1440px, so Edit and Delete are not
// behind a sideways scroll.

const HOOKS = [
  {
    id: 'wh-1', url: 'https://example.com/hooks/helpdesk', url_masked: 'https://example.com/…', events: ['ticket.created', 'ticket.status_changed'],
    enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'slack', last_delivery: { at: '2026-09-20T10:05:00Z', status: 405, error: 'http_status' },
  },
  {
    id: 'wh-2', url: 'https://www.example.org/teams-webhook', url_masked: 'https://www.example.org/…', events: ['ticket.resolved', 'ticket.closed'],
    enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'teams', last_delivery: { at: '2026-09-20T10:05:00Z', status: 405, error: 'http_status' },
  },
  {
    // A long Slack URL (80 characters), the longest a person is likely to paste.
    id: 'wh-3', url: 'https://hooks.slack.com/services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXXXXXXX', url_masked: 'https://hooks.slack.com/…', events: ['*'],
    enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'slack', last_delivery: { at: '2026-09-20T10:05:00Z', status: 200 },
  },
]

async function openTable(page: import('@playwright/test').Page) {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockAdminApi(page, { short: true })
  await page.route('**/api/v1/admin/webhooks', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: HOOKS }) : route.fallback())
  await page.goto('/admin/webhooks')
}

const linesOf = (el: Element) => {
  const r = document.createRange()
  r.selectNodeContents(el)
  return new Set([...r.getClientRects()].map((q) => Math.round(q.top))).size
}

test('the table fits its box at 1440px, so Edit and Delete are not behind a scroll', async ({ page }) => {
  await openTable(page)
  const table = page.locator('table').first()
  await expect(table.getByRole('button', { name: 'Delete' }).first()).toBeVisible()
  const m = await table.evaluate((t) => {
    const wrap = t.parentElement!
    return { scroll: t.scrollWidth, client: wrap.clientWidth }
  })
  expect(m.scroll, `table ${m.scroll}px wide in a ${m.client}px box`).toBeLessThanOrEqual(m.client)
  for (const b of await table.getByRole('button', { name: 'Delete' }).all()) {
    const wrapBox = (await table.evaluate((t) => { const r = t.parentElement!.getBoundingClientRect(); return { right: r.right } }))
    const box = await b.boundingBox()
    expect(box!.x + box!.width, 'Delete is inside the box').toBeLessThanOrEqual(wrapBox.right)
  }
})

test('the 80-character Slack URL takes at most 3 lines', async ({ page }) => {
  await openTable(page)
  const cell = page.getByRole('cell', { name: /^https:\/\/hooks\.slack\.com\/services/ })
  await expect(cell).toBeVisible()
  expect(await cell.locator('div').first().evaluate(linesOf), 'the URL text, not the format line under it').toBeLessThanOrEqual(3)
})

test('the URL column keeps room to read a URL', async ({ page }) => {
  await openTable(page)
  const cell = page.getByRole('cell', { name: 'https://example.com/hooks/helpdesk' })
  await expect(cell).toBeVisible()
  const box = await cell.boundingBox()
  expect(box!.width, 'the URL cell is wide enough to read a URL').toBeGreaterThanOrEqual(200)
  // The cell grows with its row, so count the lines of the URL text itself.
  const lines = await cell.locator('div').first().evaluate(linesOf)
  expect(lines, 'the URL does not wrap onto many lines').toBeLessThanOrEqual(2)
})
