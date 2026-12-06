import { describe, expect, it } from 'vitest'
import { CUSTOM_FIELD_CHANGED, changedFieldName } from './customFieldAudit'

describe('CUSTOM_FIELD_CHANGED', () => {
  it('is the action the server writes', () => {
    expect(CUSTOM_FIELD_CHANGED).toBe('custom_field_changed')
  })
})

// The entry holds the field's name on both sides of a replaced value, so the
// views say the name: it comes from after, and from before when after has none.
describe('changedFieldName', () => {
  it('is the name on the after side', () => {
    expect(changedFieldName({ before: { field_name: 'Old' }, after: { field_name: 'Serial' } })).toBe('Serial')
  })

  it('falls back to the before side when after holds none', () => {
    expect(changedFieldName({ before: { field_name: 'Serial' }, after: {} })).toBe('Serial')
    expect(changedFieldName({ before: { field_name: 'Serial' }, after: null })).toBe('Serial')
    expect(changedFieldName({ before: { field_name: 'Serial' } })).toBe('Serial')
  })

  it('is null when the entry carries no name', () => {
    expect(changedFieldName({})).toBeNull()
    expect(changedFieldName({ before: null, after: null })).toBeNull()
    expect(changedFieldName({ before: {}, after: {} })).toBeNull()
  })

  it('is null for an empty name', () => {
    expect(changedFieldName({ after: { field_name: '' } })).toBeNull()
  })

  it('is null for a name that is not a string', () => {
    for (const bad of [42, true, null, ['Serial'], { name: 'Serial' }]) {
      expect(changedFieldName({ after: { field_name: bad } })).toBeNull()
    }
  })
})
