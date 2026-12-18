import { describe, expect, it, vi } from 'vitest'
import { reauth } from './reauth'

describe('the shared re-authentication request', () => {
  it('is one pending promise however many ask', async () => {
    const a = reauth.request()
    const b = reauth.request()
    expect(a).toBe(b)
    expect(reauth.isOpen()).toBe(true)
    reauth.settle(true)
    await expect(Promise.all([a, b])).resolves.toEqual([true, true])
    expect(reauth.isOpen()).toBe(false)
  })

  it('starts a new one after the last settled', async () => {
    const a = reauth.request()
    reauth.settle(false)
    await expect(a).resolves.toBe(false)
    const b = reauth.request()
    expect(b).not.toBe(a)
    reauth.settle(true)
    await expect(b).resolves.toBe(true)
  })

  it('tells subscribers when it opens and closes, and stops when they unsubscribe', () => {
    const seen = vi.fn()
    const off = reauth.subscribe(() => seen(reauth.isOpen()))
    void reauth.request()
    reauth.settle(false)
    off()
    void reauth.request()
    reauth.settle(false)
    expect(seen.mock.calls.map((c) => c[0])).toEqual([true, false])
  })

  it('ignores a settle with nothing pending', () => {
    expect(() => reauth.settle(true)).not.toThrow()
  })
})
