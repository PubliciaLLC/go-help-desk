import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { api } from './client'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// A restricted session (S1) is sent to the cleanup screen by any 403 whose code
// is mfa_cleanup_required. Every other 403 is left exactly as it was.

const original = window.location
const originalAdapter = api.defaults.adapter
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
      get href() { return `http://localhost${pathname}${search}` },
      set href(v: string) { assigned = v },
    },
  })
}

function refuse(code: string) {
  api.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    const response = {
      data: { error: { code, message: 'nope' } }, status: 403, statusText: 'Forbidden', headers: {}, config,
    }
    throw new AxiosError('failed', '403', config, null, response as never)
  }
}

beforeEach(() => {
  sessionStorage.clear()
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
  api.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
})

describe('403 mfa_cleanup_required', () => {
  it('sends the browser to the cleanup screen and remembers where it was', async () => {
    at('/tickets', '?page=2')
    refuse('mfa_cleanup_required')
    await expect(api.get('/tickets')).rejects.toMatchObject({ response: { status: 403 } })
    expect(assigned).toBe('/mfa-cleanup')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/tickets?page=2')
  })

  it('does not send the cleanup screen to itself', async () => {
    at('/mfa-cleanup')
    refuse('mfa_cleanup_required')
    await expect(api.get('/me/connections')).rejects.toMatchObject({ response: { status: 403 } })
    expect(assigned).toBeUndefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it.each([
    ['a plain forbidden', 'forbidden'],
    ['a refused factor enrolment', 'mfa_enrollment_required'],
    ['a role that requires a passkey refusing a code', 'passkey_required'],
  ])('leaves %s exactly as it was', async (_label, code) => {
    at('/tickets')
    refuse(code)
    await expect(api.get('/tickets')).rejects.toMatchObject({ response: { status: 403, data: { error: { code } } } })
    expect(assigned).toBeUndefined()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })
})
