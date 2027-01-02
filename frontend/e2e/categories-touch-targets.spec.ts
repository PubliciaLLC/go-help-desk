import { test, expect, type Page } from '@playwright/test'
import { mockAdminApi } from './mock'

// #571: in the expanded panels of the Categories tree, the "Remove group" and
// "Remove assignment" buttons and the drag handles were 12 to 16px, on a screen
// where a mistaken tap on a destructive button is easy. "Remove assignment"
// was also hover-only, so on a touch screen (no hover) it was never shown.
// Same rule as the row actions (touchTargets.ts): on a coarse pointer every one
// is on screen and at least 44px square.

const assignment = (scope: string) => ({
  id: `asg-${scope}`,
  field_def_id: 'fld-1',
  field_def: { id: 'fld-1', name: 'Serial number', field_type: 'text', sort_order: 1, active: true },
  scope_type: scope,
  scope_id: `${scope}-1`,
  sort_order: 0,
  visible_on_new: true,
  required_on_new: false,
})

async function mockTree(page: Page) {
  await mockAdminApi(page)
  const fields = (path: string, scope: string) =>
    page.route(`**/api/v1/admin/categories/${path}`, (route) =>
      route.request().method() === 'GET' ? route.fulfill({ json: [assignment(scope)] }) : route.fallback())
  await fields('cat-1/fields', 'category')
  await fields('cat-1/types/ty-1/fields', 'type')
  await fields('cat-1/types/ty-1/items/it-1/fields', 'item')
}

// Opens the category, then its type, then its item, so every level's panels are
// on screen (an item has fields but no groups: two Groups panels, three Fields
// panels).
async function expandAll(page: Page) {
  for (let level = 1; level <= 3; level++) {
    await page.getByRole('button', { name: 'Expand' }).first().click()
    await expect(page.getByTitle('Remove assignment', { exact: true })).toHaveCount(level)
  }
}

for (const width of [320, 375]) {
  test.describe(`touch ${width}px`, () => {
    test.use({ hasTouch: true })

    test(`Remove group, Remove assignment and the drag handles are shown and 44px: ${width}px`, async ({ page }) => {
      await mockTree(page)
      await page.setViewportSize({ width, height: 844 })
      await page.goto('/admin/categories')
      await expect(page.getByRole('heading', { level: 1, name: 'Categories' })).toBeVisible()
      await expandAll(page)

      for (const [title, count] of [['Remove group', 2], ['Remove assignment', 3], ['Reorder', 3]] as const) {
        const controls = title === 'Reorder' ? page.getByRole('button', { name: /^Reorder / }) : page.getByTitle(title, { exact: true })
        await expect(controls, `${title} count`).toHaveCount(count)
        for (const c of await controls.all()) {
          const box = await c.boundingBox()
          expect(box, `${title} has a box`).not.toBeNull()
          expect(box!.height, `${title} height`).toBeGreaterThanOrEqual(44)
          expect(box!.width, `${title} width`).toBeGreaterThanOrEqual(44)
          expect(box!.x + box!.width, `${title} inside viewport`).toBeLessThanOrEqual(width)
          // Hidden until hover on a mouse; a touch screen has no hover.
          expect(await c.evaluate((el) => getComputedStyle(el).opacity), `${title} is shown`).toBe('1')
        }
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
    })
  })
}

// On a mouse the destructive "Remove assignment" stays hover-revealed, as every
// other row action is.
test('on a mouse Remove assignment is hidden until the row is hovered or focused', async ({ page }) => {
  await mockTree(page)
  await page.goto('/admin/categories')
  await expect(page.getByRole('heading', { level: 1, name: 'Categories' })).toBeVisible()
  await page.getByRole('button', { name: 'Expand' }).first().click()
  const remove = page.getByTitle('Remove assignment', { exact: true })
  await expect(remove).toHaveCount(1)
  expect(await remove.evaluate((el) => getComputedStyle(el).opacity)).toBe('0')
  await remove.focus()
  expect(await remove.evaluate((el) => getComputedStyle(el).opacity)).toBe('1')
})
