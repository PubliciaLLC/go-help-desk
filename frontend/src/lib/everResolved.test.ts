import { describe, expect, it } from 'vitest'
import { everResolved } from './everResolved'

describe('everResolved', () => {
  it.each([
    ['a ticket never resolved', {}, false],
    ['resolved now', { resolved_at: '2026-01-01T00:00:00Z' }, true],
    ['closed from an open status', { closed_at: '2026-01-01T00:00:00Z' }, true],
    ['reopened: the stamps are cleared, the count is not', { reopen_count: 1 }, true],
    ['a count of zero is not a reopen', { reopen_count: 0 }, false],
  ])('%s', (_name, ticket, want) => {
    expect(everResolved(ticket)).toBe(want)
  })
})
