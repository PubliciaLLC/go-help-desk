import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { openPasskeyEnrolAfterCode } from './enrolNow'
import { RETURN_TO_KEY } from './returnTo'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// A session that has just verified its code on the cleanup screen and now owes
// a first passkey (S1 verify escape) is sent to the sign-in page's passkey step.

const original = window.location
let assigned: string | undefined

beforeEach(() => {
  sessionStorage.clear()
  assigned = undefined
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: {
      pathname: '/mfa-cleanup',
      search: '',
      origin: 'http://localhost',
      assign: (v: string) => { assigned = v },
    },
  })
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

describe('openPasskeyEnrolAfterCode', () => {
  it('clears the stored user so the sign-in page does not treat the session as signed in', () => {
    const user = { id: 'u-1', email: 'sam@example.com' } as User
    useAuthStore.setState({ user })
    openPasskeyEnrolAfterCode()
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('leaves the remembered return-to as the cleanup screen found it', () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/tickets?page=2')
    openPasskeyEnrolAfterCode()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/tickets?page=2')
  })

  it('opens the sign-in page at the passkey enrolment step', () => {
    openPasskeyEnrolAfterCode()
    expect(assigned).toBe('/login?sso_step=passkey_enroll')
  })
})
