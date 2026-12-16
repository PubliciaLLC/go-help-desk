import { test, expect } from '@playwright/test'
import { mockAdminApi } from './mock'

// The Webhooks table: with break-all on the URL cell and auto table layout, the
// column's smallest width is one character, so the other columns took the room
// and a URL wrapped a few letters per line (shot 18). The URL keeps a readable
// width; the table scrolls inside its own box when the screen is too narrow.

const HOOKS = [
  {
    id: 'wh-1', url: 'https://example.com/hooks/helpdesk', url_masked: 'https://example.com/…', events: ['ticket.created', 'ticket.status_changed'],
    enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'slack', last_delivery: { at: '2026-09-20T10:05:00Z', status: 405, error: 'http_status' },
  },
  {
    id: 'wh-2', url: 'https://www.example.org/teams-webhook', url_masked: 'https://www.example.org/…', events: ['ticket.resolved', 'ticket.closed'],
    enabled: true, created_at: '2026-09-20T10:05:00Z', payload_format: 'teams', last_delivery: { at: '2026-09-20T10:05:00Z', status: 405, error: 'http_status' },
  },
]

test('the URL column keeps room to read a URL', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockAdminApi(page, { short: true })
  await page.route('**/api/v1/admin/webhooks', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: HOOKS }) : route.fallback())
  await page.goto('/admin/webhooks')
  const cell = page.getByRole('cell', { name: 'https://example.com/hooks/helpdesk' })
  await expect(cell).toBeVisible()
  const box = await cell.boundingBox()
  expect(box!.width, 'the URL cell is wide enough to read a URL').toBeGreaterThanOrEqual(200)
  // The cell grows with its row, so count the lines of the URL text itself.
  const lines = await cell.evaluate((el) => {
    const r = document.createRange()
    r.selectNodeContents(el)
    return new Set([...r.getClientRects()].map((q) => Math.round(q.top))).size
  })
  expect(lines, 'the URL does not wrap onto many lines').toBeLessThanOrEqual(2)
})
