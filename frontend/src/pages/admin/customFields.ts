import { type QueryClient } from '@tanstack/react-query'
import { listCategoryAssignments, listTypeAssignments, listItemAssignments, createCategoryAssignment, createTypeAssignment, createItemAssignment, updateCategoryAssignment, updateTypeAssignment, updateItemAssignment, deleteCategoryAssignment, deleteTypeAssignment, deleteItemAssignment } from '@/api/admin'
import { TOUCH_SIZE } from '@/components/admin/touchTargets'
import type { FieldPlacement } from '@/api/types'

// Every call a field's row makes lives under the list's key, so one invalidate of
// ['admin', 'custom-fields', id] refreshes that row's places and counts together.
export const FIELDS_KEY = ['admin', 'custom-fields'] as const
export const placesKey = (id: string) => [...FIELDS_KEY, id, 'assignments'] as const
export const usageKey = (id: string) => [...FIELDS_KEY, id, 'usage'] as const

// What the Categories page, the new-ticket form and the ticket card cached about
// a field or its places: the first holds one level's attachments, the second a
// classification's resolved fields (cached for 30 seconds, so a stale list would
// outlive the change). Anything that changes either must clear both.
export function invalidateForms(qc: QueryClient) {
  qc.invalidateQueries({ queryKey: ['ctiFields'] })
  qc.invalidateQueries({ queryKey: ['ctiFieldsResolved'] })
}

// Small buttons are h-8; a finger needs 44px.
export const BTN_TOUCH = 'pointer-coarse:min-h-11 pointer-coarse:min-w-11'
export const CHECK_LABEL = `inline-flex cursor-pointer select-none items-center gap-2 text-sm text-fg-soft ${TOUCH_SIZE}`
export const LABEL = 'block text-xs font-medium uppercase tracking-wide text-fg-faint'
export const SECTION_HEAD = 'text-xs font-semibold uppercase tracking-wide text-fg-faint'

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

// ── Where it appears ──────────────────────────────────────────────────────────

export interface Scope { categoryId: string; typeId?: string; itemId?: string }
interface PlaceInput { field_def_id: string; visible_on_new: boolean; required_on_new: boolean }
// visible_to_guests is sent for a category's own attachment only; the server
// refuses it on a type or an item, where no guest can reach the field (#627).
export interface PlacePatch { visible_on_new?: boolean; required_on_new?: boolean; visible_to_guests?: boolean; required_to_resolve?: boolean }

export const scopeOf = (p: FieldPlacement): Scope => ({ categoryId: p.category.id, typeId: p.type?.id, itemId: p.item?.id })

// The three levels have three sets of routes; the scope says which to use.
export function listPlaces(s: Scope) {
  if (s.itemId && s.typeId) return listItemAssignments(s.categoryId, s.typeId, s.itemId)
  if (s.typeId) return listTypeAssignments(s.categoryId, s.typeId)
  return listCategoryAssignments(s.categoryId)
}
export function createPlace(s: Scope, input: PlaceInput) {
  if (s.itemId && s.typeId) return createItemAssignment(s.categoryId, s.typeId, s.itemId, input)
  if (s.typeId) return createTypeAssignment(s.categoryId, s.typeId, input)
  return createCategoryAssignment(s.categoryId, input)
}
export function updatePlace(s: Scope, id: string, patch: PlacePatch) {
  if (s.itemId && s.typeId) return updateItemAssignment(s.categoryId, s.typeId, s.itemId, id, patch)
  if (s.typeId) return updateTypeAssignment(s.categoryId, s.typeId, id, patch)
  return updateCategoryAssignment(s.categoryId, id, patch)
}
export function deletePlace(s: Scope, id: string) {
  if (s.itemId && s.typeId) return deleteItemAssignment(s.categoryId, s.typeId, s.itemId, id)
  if (s.typeId) return deleteTypeAssignment(s.categoryId, s.typeId, id)
  return deleteCategoryAssignment(s.categoryId, id)
}

export const pathOf = (p: FieldPlacement) => [p.category.name, p.type?.name, p.item?.name].filter(Boolean).join(' › ')
export const isArchived = (p: FieldPlacement) => !p.category.active || p.type?.active === false || p.item?.active === false
