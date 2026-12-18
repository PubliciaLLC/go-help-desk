import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { openMfaCleanup } from './mfaCleanup'
import { RETURN_TO_KEY } from './returnTo'

// Sending a person to the cleanup screen after a removal from the Account page:
// the page they were on is remembered first, so a verified proof goes back to it.

const original = window.location
let assigned: string | undefined

function at(pathname: string, search = '') {
  assigned = undefined
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: {
      pathname,
      search,
      origin: 'http://localhost',
      assign: (v: string) => { assigned = v },
    },
  })
}

beforeEach(() => {
  sessionStorage.clear()
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
  vi.restoreAllMocks()
})

describe('openMfaCleanup', () => {
  it('remembers the page it was on, then opens the cleanup screen', () => {
    at('/account', '?tab=security')
    openMfaCleanup({ removedPasskey: false })
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/account?tab=security')
    expect(assigned).toBe('/mfa-cleanup')
  })

  it('says so when the removed passkey was the one this session signed in with', () => {
    at('/account')
    openMfaCleanup({ removedPasskey: true })
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/account')
    expect(assigned).toBe('/mfa-cleanup?removedPasskey=1')
  })

  it('does not remember the cleanup screen itself', () => {
    at('/mfa-cleanup')
    openMfaCleanup({ removedPasskey: false })
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(assigned).toBe('/mfa-cleanup')
  })
})
