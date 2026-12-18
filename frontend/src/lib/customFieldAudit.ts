// custom_field_changed: a value on a ticket changed after it was filed. The
// entry holds the field's id, its name and whether it holds a value, never the
// value. A replaced value has the same two sides, so a diff of them shows
// nothing: the views say the field's name instead.
export const CUSTOM_FIELD_CHANGED = 'custom_field_changed'

interface Sides {
  before?: Record<string, unknown> | null
  after?: Record<string, unknown> | null
}

// The name of the field the entry changed, or null when it carries none (a
// viewer who is not shown the diff, an entry from before names were recorded).
export function changedFieldName(e: Sides): string | null {
  const n = e.after?.field_name ?? e.before?.field_name
  return typeof n === 'string' && n !== '' ? n : null
}
