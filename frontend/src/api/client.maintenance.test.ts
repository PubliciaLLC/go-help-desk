import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { api } from './client'
import { maintenance } from '@/lib/maintenance'

// #873: a 503 `maintenance` means the server is waiting for a secrets rotation.
// The open tab enters the maintenance state, and it never sends the person to
// sign in, because the next sign-in would be refused the same way.

let assigned: string | undefined
const original = window.location
const originalAdapter = api.defaults.adapter

function serve(status: number, data: unknown) {
  api.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    const response = { data, status, statusText: '', headers: {}, config }
    throw new AxiosError('failed', String(status), config, null, response as never)
  }
}

beforeEach(() => {
  assigned = undefined
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: {
      pathname: '/tickets',
      search: '',
      get href() { return 'http://localhost/tickets' },
      set href(v: string) { assigned = v },
    },
  })
})

afterEach(() => {
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
  api.defaults.adapter = originalAdapter
})

describe('503 maintenance', () => {
  it('enters the maintenance state and rejects the call', async () => {
    serve(503, { error: { code: 'maintenance', message: 'Maintenance in progress. Try again later.' } })
    await expect(api.get('/tickets')).rejects.toMatchObject({ response: { status: 503 } })
    expect(maintenance.isActive()).toBe(true)
    expect(assigned).toBeUndefined()
  })

})

describe('503 without the maintenance code', () => {
  it('is left as it was: no maintenance state, no redirect', async () => {
    const enter = vi.spyOn(maintenance, 'enter')
    serve(503, { error: { code: 'service_unavailable', message: 'proxy says no' } })
    await expect(api.get('/tickets')).rejects.toBeTruthy()
    expect(enter).not.toHaveBeenCalled()
    expect(assigned).toBeUndefined()
    enter.mockRestore()
  })
})
