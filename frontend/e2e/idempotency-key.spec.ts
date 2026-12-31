import { test, expect } from '@playwright/test'
import { mockApi, mockCti, ME_REPORTER, ME_ADMIN, TICKET_DETAIL } from './mock'

// The browser really puts the Idempotency-Key on the wire: the unit tests spy on
// the axios instance, so only this shows that the header leaves the page. A first
// answer of 500 outcome_unknown, then the same request again, is the case the key
// exists for: the retry must carry the key the first one had.
const UNKNOWN = {
  status: 500,
  json: { error: { code: 'outcome_unknown', message: 'The change may have been saved.' } },
}
const SENT_AGAIN = 'We could not confirm this was saved. Try again: it will not be sent twice.'

test('a new ticket carries an Idempotency-Key, and the retry after outcome_unknown carries the same one', async ({ page }) => {
  await mockApi(page, { me: ME_REPORTER })
  await mockCti(page)
  const keys: Array<string | undefined> = []
  await page.route('**/api/v1/tickets', async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    keys.push(route.request().headers()['idempotency-key'])
    if (keys.length === 1) return route.fulfill(UNKNOWN)
    return route.fulfill({ status: 201, json: { id: 'tk-new', tracking_number: 'GHD-2026-000099' } })
  })
  await page.goto('/tickets/new')
  await page.getByLabel('Category').selectOption('cat-hw')
  await page.getByLabel('Subject').fill('Dock dead')
  await page.getByRole('textbox', { name: 'Description *' }).fill('It stopped working')
  await page.getByRole('button', { name: /^Submit ticket/ }).click()
  await expect(page.getByText(SENT_AGAIN)).toBeVisible()
  await page.getByRole('button', { name: /^Submit ticket/ }).click()

  await expect.poll(() => keys.length).toBe(2)
  expect(keys[0]).toMatch(/^[\x21-\x7E]{1,128}$/)
  expect(keys[1]).toBe(keys[0])
})

test('a reply carries an Idempotency-Key, and the retry after outcome_unknown carries the same one', async ({ page }) => {
  await mockApi(page, { me: ME_ADMIN })
  const keys: Array<string | undefined> = []
  await page.route(`**/api/v1/tickets/${TICKET_DETAIL.id}/replies`, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    keys.push(route.request().headers()['idempotency-key'])
    if (keys.length === 1) return route.fulfill(UNKNOWN)
    return route.fulfill({ status: 201, json: { id: 'rp-new', body: 'x' } })
  })
  await page.goto(`/tickets/${TICKET_DETAIL.id}`)
  await page.getByRole('button', { name: /switch to plain editor/i }).click()
  await page.getByRole('textbox', { name: 'Work log entry' }).fill('Swapped the switch')
  await page.getByRole('button', { name: 'Save entry' }).click()
  await expect(page.getByText(SENT_AGAIN)).toBeVisible()
  await page.getByRole('button', { name: 'Save entry' }).click()

  await expect.poll(() => keys.length).toBe(2)
  expect(keys[0]).toMatch(/^[\x21-\x7E]{1,128}$/)
  expect(keys[1]).toBe(keys[0])
})
