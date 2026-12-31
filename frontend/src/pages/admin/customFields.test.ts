import { afterEach, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { createPlace, deletePlace, listPlaces, updatePlace } from './customFields'

afterEach(() => vi.restoreAllMocks())

// The Categories and Custom Fields pages both go through these, so a wrong level
// here would attach a field to the wrong node on either page.
it.each([
  ['a category', { categoryId: 'c' }, '/admin/categories/c/fields'],
  ['a type', { categoryId: 'c', typeId: 't' }, '/admin/categories/c/types/t/fields'],
  ['an item', { categoryId: 'c', typeId: 't', itemId: 'i' }, '/admin/categories/c/types/t/items/i/fields'],
])('uses the routes of %s', async (_, scope, path) => {
  const answer = { data: [] } as never
  const get = vi.spyOn(api, 'get').mockResolvedValue(answer)
  const post = vi.spyOn(api, 'post').mockResolvedValue(answer)
  const patch = vi.spyOn(api, 'patch').mockResolvedValue(answer)
  const del = vi.spyOn(api, 'delete').mockResolvedValue(answer)
  const input = { field_def_id: 'f', visible_on_new: true, required_on_new: false }

  await listPlaces(scope)
  await createPlace(scope, input)
  await updatePlace(scope, 'a', { required_on_new: true })
  await deletePlace(scope, 'a')

  expect(get.mock.calls[0][0]).toBe(path)
  expect(post.mock.calls[0].slice(0, 2)).toEqual([path, input])
  expect(patch.mock.calls[0].slice(0, 2)).toEqual([`${path}/a`, { required_on_new: true }])
  expect(del.mock.calls[0][0]).toBe(`${path}/a`)
})
