import { describe, expect, it } from 'vitest'
import type { SiteConfig } from '@/api/admin'
import { mayAddCopies } from './copyPosition'

// S6: a requester may copy only where the guest position is not Off.
const site = (p: Partial<SiteConfig>): SiteConfig => ({ name: 'Help', logo_url: '', version: 't', ...p } as SiteConfig)

describe('mayAddCopies', () => {
  it.each([
    ['requester, guest submission', site({ ticket_cc_enabled: true, guest_submission_enabled: true }), false, true],
    ['requester, copy recipients only', site({ ticket_cc_enabled: true, guest_cc_enabled: true }), false, true],
    ['requester, position Off', site({ ticket_cc_enabled: true, guest_submission_enabled: false, guest_cc_enabled: false }), false, false],
    ['requester, Off with the position absent', site({ ticket_cc_enabled: true }), false, false],
    ['staff, position Off', site({ ticket_cc_enabled: true, guest_submission_enabled: false, guest_cc_enabled: false }), true, true],
    ['requester, copy recipients off', site({ ticket_cc_enabled: false, guest_cc_enabled: true }), false, false],
    ['staff, copy recipients off', site({ ticket_cc_enabled: false }), true, false],
    ['no site yet', undefined, false, false],
  ])('%s', (_name, s, staff, want) => {
    expect(mayAddCopies(s, staff)).toBe(want)
  })
})
