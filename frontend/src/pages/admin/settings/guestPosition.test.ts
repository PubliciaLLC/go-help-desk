import { describe, expect, it } from 'vitest'
import {
  guestLinksAllowed,
  guestPositionOf,
  guestPositionWrites,
  type GuestPosition,
} from './guestPosition'

// The pure helpers behind the guest radio group. A reader is a function from a
// stored key to its value, the way the settings draft and the wizard supply one.

const reader = (values: Record<string, unknown>) => (k: string) => values[k]

describe('guestPositionOf', () => {
  it.each([
    ['nothing stored', {}, 'off'],
    ['both explicitly false', { guest_submission_enabled: false, guest_cc_enabled: false }, 'off'],
    ['copy recipients only', { guest_cc_enabled: true }, 'cc'],
    ['copy recipients only, submission false', { guest_submission_enabled: false, guest_cc_enabled: true }, 'cc'],
    ['guest submission', { guest_submission_enabled: true }, 'submission'],
    ['guest submission with copies on', { guest_submission_enabled: true, guest_cc_enabled: true }, 'submission'],
    ['truthy but not true is off', { guest_submission_enabled: 'yes', guest_cc_enabled: 1 }, 'off'],
  ] as Array<[string, Record<string, unknown>, GuestPosition]>)('%s reads as %s', (_n, values, want) => {
    expect(guestPositionOf(reader(values))).toBe(want)
  })
})

describe('guestLinksAllowed', () => {
  it.each([
    ['off', {}, false],
    ['copy recipients only', { guest_cc_enabled: true }, true],
    ['guest submission', { guest_submission_enabled: true }, true],
    ['both', { guest_submission_enabled: true, guest_cc_enabled: true }, true],
  ] as Array<[string, Record<string, unknown>, boolean]>)('%s allows guest links: %s', (_n, values, want) => {
    expect(guestLinksAllowed(reader(values))).toBe(want)
  })
})

describe('guestPositionWrites', () => {
  it.each([
    ['off', 'off', { guest_submission_enabled: false, guest_cc_enabled: false }],
    ['copy recipients only', 'cc', { guest_submission_enabled: false, guest_cc_enabled: true }],
    ['guest submission', 'submission', { guest_submission_enabled: true }],
  ] as Array<[string, GuestPosition, Record<string, boolean>]>)('choosing %s writes %j', (_n, p, want) => {
    expect(guestPositionWrites(p)).toEqual(want)
  })

  it('guest submission leaves guest_cc_enabled out of the write', () => {
    expect('guest_cc_enabled' in guestPositionWrites('submission')).toBe(false)
  })

  it.each(['off', 'cc', 'submission'] as GuestPosition[])('round-trips %s through the stored keys', (p) => {
    const stored = guestPositionWrites(p)
    expect(guestPositionOf(reader(stored))).toBe(p)
  })
})
