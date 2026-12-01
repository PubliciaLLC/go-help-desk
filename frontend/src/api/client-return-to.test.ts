import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import type { AxiosError } from 'axios'
import { api } from './client'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// A 401 sends the person to /login. Where they were, query included, is kept
// for the sign-in to read: the consent page (H6) is nothing without its
// ?request= handle, and an interceptor that stored only the path would bring
// them back to an empty page.

describe('401 interceptor and ghd:return-to', () => {
  let assigned: string | undefined
  const original = window.location

  beforeEach(() => {
    assigned = undefined
    sessionStorage.clear()
  })
  afterEach(() => {
    Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
    sessionStorage.clear()
  })

  function stubLocation(pathname: string, search = '') {
    Object.defineProperty(window, 'location', {
      configurable: true,
      writable: true,
      value: {
        // The stack's rememberReturnTo resolves a path against the origin before
        // keeping it, so a stub without one keeps nothing.
        origin: 'http://localhost',
        pathname,
        search,
        get href() {
          return 'http://localhost' + pathname + search
        },
        set href(v: string) {
          assigned = v
        },
      },
    })
  }

  function rejection(): (err: unknown) => Promise<unknown> {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const handlers = (api.interceptors.response as any).handlers as Array<{ rejected: (e: unknown) => Promise<unknown> }>
    return handlers.find((x) => x && typeof x.rejected === 'function')!.rejected
  }

  function failed(status: number, code = '') {
    const err = new Error('failed') as AxiosError
    err.isAxiosError = true
    err.toJSON = () => ({})
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    err.response = { data: code ? { error: { code } } : {}, status, statusText: '', headers: {}, config: {} as any }
    return err
  }

  it('stores the path and the query before it navigates to /login', async () => {
    stubLocation('/connect', '?request=abc123')
    await expect(rejection()(failed(401))).rejects.toBeDefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/connect?request=abc123')
    expect(assigned).toBe('/login')
  })

  it('stores a path with no query as the path alone', async () => {
    stubLocation('/tickets')
    await expect(rejection()(failed(401))).rejects.toBeDefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/tickets')
  })

  it('stores nothing on the login page, which does not redirect either', async () => {
    stubLocation('/login', '?error=idp_error')
    await expect(rejection()(failed(401))).rejects.toBeDefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(assigned).toBeUndefined()
  })

  it('stores nothing for a refused proof, which keeps the session', async () => {
    stubLocation('/connect', '?request=abc123')
    await expect(rejection()(failed(401, 'invalid_mfa_code'))).rejects.toBeDefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('stores nothing for a failure that is not a 401', async () => {
    stubLocation('/connect', '?request=abc123')
    await expect(rejection()(failed(403, 'reauth_required'))).rejects.toBeDefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })
})
