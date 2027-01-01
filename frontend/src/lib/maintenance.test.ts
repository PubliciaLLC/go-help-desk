import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { healthState, maintenance } from './maintenance'

// #873: an open tab that hears "maintenance" from the server shows the
// maintenance screen until /health says the server is back.

beforeEach(() => {
  vi.restoreAllMocks()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function answer(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })))
}

describe('the maintenance state of this tab', () => {
  it('starts out of maintenance, enters once, and tells subscribers once', () => {
    const seen = vi.fn()
    const off = maintenance.subscribe(seen)
    expect(maintenance.isActive()).toBe(false)
    maintenance.enter()
    maintenance.enter()
    expect(maintenance.isActive()).toBe(true)
    expect(seen).toHaveBeenCalledTimes(1)
    off()
  })
})

describe('healthState', () => {
  it('is ok for 200 {"status":"ok"}', async () => {
    answer(200, { status: 'ok' })
    await expect(healthState()).resolves.toBe('ok')
  })

  it('is maintenance for 503 {"status":"maintenance"}', async () => {
    answer(503, { status: 'maintenance' })
    await expect(healthState()).resolves.toBe('maintenance')
  })

  it('is down for anything else, and for a network error', async () => {
    answer(502, '<html>bad gateway</html>')
    await expect(healthState()).resolves.toBe('down')
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline') }))
    await expect(healthState()).resolves.toBe('down')
  })

  it('asks for a fresh answer and sends no credentials', async () => {
    answer(200, { status: 'ok' })
    await healthState()
    expect(fetch).toHaveBeenCalledWith('/health', { cache: 'no-store', credentials: 'omit' })
  })
})
