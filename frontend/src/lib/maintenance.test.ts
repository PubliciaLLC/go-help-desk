import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HEALTH_TIMEOUT_MS, healthState, holdsToken, maintenance } from './maintenance'

// #873: an open tab that hears "maintenance" from the server shows the
// maintenance screen until /health says the server is back.

beforeEach(() => {
  vi.restoreAllMocks()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function answer(status: number, body: string) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(body, { status })))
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

  it('settles a pending "Confirm it\'s you" as refused, so the dialog does not sit over the screen', async () => {
    // A fresh copy of both modules: the state above is shared by this file.
    vi.resetModules()
    const fresh = await import('./maintenance')
    const freshReauth = await import('./reauth')
    const proof = freshReauth.reauth.request()
    fresh.maintenance.enter()
    await expect(proof).resolves.toBe(false)
    expect(freshReauth.reauth.isOpen()).toBe(false)
  })
})

describe('holdsToken', () => {
  it('is true for the pages that keep a one-time token only in memory', () => {
    for (const path of ['/g', '/g/', '/verify-email', '/reset-password', '/reset-password/x']) {
      expect(holdsToken(path)).toBe(true)
    }
  })

  it('is false for every other page, including ones that only share a prefix', () => {
    for (const path of ['/', '/tickets', '/tickets/1', '/gx', '/reset', '/verify']) {
      expect(holdsToken(path)).toBe(false)
    }
  })
})

describe('healthState', () => {
  it('is ok only for 200 {"status":"ok"}', async () => {
    answer(200, '{"status":"ok"}')
    await expect(healthState()).resolves.toBe('ok')
  })

  it('is maintenance for 503 {"status":"maintenance"}', async () => {
    answer(503, '{"status":"maintenance"}')
    await expect(healthState()).resolves.toBe('maintenance')
  })

  it('is down for a 200 whose body is not the ok answer', async () => {
    answer(200, '<html>the proxy says hello</html>')
    await expect(healthState()).resolves.toBe('down')
    answer(200, '{"status":"nope"}')
    await expect(healthState()).resolves.toBe('down')
  })

  it('is down for a 503 that does not say maintenance', async () => {
    answer(503, '{"status":"down"}')
    await expect(healthState()).resolves.toBe('down')
    answer(503, '<html>bad gateway</html>')
    await expect(healthState()).resolves.toBe('down')
  })

  it('is down for a network error', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline') }))
    await expect(healthState()).resolves.toBe('down')
  })

  it('is down when the server does not answer within the timeout', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', vi.fn((_url: string, init: RequestInit) => new Promise((_resolve, reject) => {
      init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
    })))
    const pending = healthState()
    await vi.advanceTimersByTimeAsync(HEALTH_TIMEOUT_MS)
    await expect(pending).resolves.toBe('down')
  })

  it('asks for a fresh answer and sends no credentials', async () => {
    answer(200, '{"status":"ok"}')
    await healthState()
    expect(fetch).toHaveBeenCalledWith('/health', expect.objectContaining({ cache: 'no-store', credentials: 'omit' }))
  })
})
