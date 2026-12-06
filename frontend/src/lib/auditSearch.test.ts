import { describe, expect, it } from 'vitest'
import { parseAuditSearch } from './auditSearch'

const KEY = '11111111-1111-4111-8111-111111111111'

describe('parseAuditSearch', () => {
  it('keeps a credential_id that is a UUID, in either case', () => {
    expect(parseAuditSearch({ credential_id: KEY })).toEqual({ credential_id: KEY })
    expect(parseAuditSearch({ credential_id: KEY.toUpperCase() })).toEqual({ credential_id: KEY.toUpperCase() })
  })

  it('drops one that is not, whatever else is in the address', () => {
    for (const bad of ['nonsense', '', 7, null, undefined, [KEY], `${KEY}x`, ` ${KEY}`, `x${KEY}`]) {
      expect(parseAuditSearch({ credential_id: bad, other: 'x' })).toEqual({})
    }
    expect(parseAuditSearch({})).toEqual({})
  })

  it('keeps nothing but the credential', () => {
    expect(parseAuditSearch({ credential_id: KEY, via: 'mcp' })).toEqual({ credential_id: KEY })
  })
})
