import { describe, expect, it } from 'vitest'
import { accessWords, lastUsedWords, returnsWords, groupByApp } from './connections'
import type { AdminConnectionView } from '@/api/types'

describe('accessWords', () => {
  it('says read and write when write is among the scopes, whatever order', () => {
    expect(accessWords(['tickets:read', 'tickets:write'])).toBe('Read and write')
    expect(accessWords(['tickets:write'])).toBe('Read and write')
  })
  it('says read only for read alone, and for nothing it knows', () => {
    expect(accessWords(['tickets:read'])).toBe('Read only')
    expect(accessWords([])).toBe('Read only')
  })
})

describe('returnsWords', () => {
  it('names an app on this computer without its address', () => {
    expect(returnsWords({ kind: 'loopback', host: '127.0.0.1' })).toBe('an app on this computer')
  })
  it('names the host of any other', () => {
    expect(returnsWords({ kind: 'web', host: 'claude.ai' })).toBe('claude.ai')
  })
})

describe('lastUsedWords', () => {
  const now = new Date('2026-03-01T12:00:00Z')
  it('is never for a connection that has not been used', () => {
    expect(lastUsedWords(null, now)).toBe('never')
  })
  it('is a time ago otherwise', () => {
    expect(lastUsedWords('2026-03-01T09:00:00Z', now)).toBe('3 hours ago')
  })
})

function row(over: Partial<AdminConnectionView> & { id: string }): AdminConnectionView {
  return {
    client_name: 'Claude',
    redirect: { kind: 'web', host: 'claude.ai' },
    scopes: ['tickets:read'],
    created_at: '2026-01-01T00:00:00Z',
    expires_at: '2026-04-01T00:00:00Z',
    last_used_at: null,
    app_id: 'a1',
    software_id: null,
    software_version: null,
    ...over,
  }
}

describe('groupByApp', () => {
  it('groups by the app id, counts, and takes the latest use', () => {
    const groups = groupByApp([
      row({ id: '1', app_id: 'a1', last_used_at: '2026-02-01T00:00:00Z' }),
      row({ id: '2', app_id: 'a2', client_name: 'Inspector' }),
      row({ id: '3', app_id: 'a1', last_used_at: '2026-02-05T00:00:00Z' }),
    ])
    expect(groups.map((g) => [g.appId, g.name, g.rows.length, g.lastUsed])).toEqual([
      ['a1', 'Claude', 2, '2026-02-05T00:00:00Z'],
      ['a2', 'Inspector', 1, null],
    ])
  })

  it('keeps the order in which apps first appear', () => {
    const groups = groupByApp([row({ id: '1', app_id: 'b' }), row({ id: '2', app_id: 'a' })])
    expect(groups.map((g) => g.appId)).toEqual(['b', 'a'])
  })

  // The guard in the API client is the last line; this is the first: a row the
  // server sent without an app id forms a group that cannot be acted on.
  it('gives a row with no app id a group of its own, with no id, never merged with another', () => {
    const groups = groupByApp([
      row({ id: '1', app_id: undefined as never, client_name: 'One' }),
      row({ id: '2', app_id: '', client_name: 'Two' }),
    ])
    expect(groups.map((g) => [g.appId, g.name])).toEqual([[null, 'One'], [null, 'Two']])
  })
})
