import { describe, expect, it, vi, afterEach } from 'vitest'
import type { InternalAxiosRequestConfig } from 'axios'
import { api, redeemCCLink } from './client'

// WP-24. POST /me/cc-link trades a converted copy link for its ticket.

const originalAdapter = api.defaults.adapter

afterEach(() => {
  api.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
})

describe('redeemCCLink', () => {
  it('posts the token to /me/cc-link and returns the ticket it opens', async () => {
    const seen: InternalAxiosRequestConfig[] = []
    api.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
      seen.push(config)
      return { data: { ticket_id: 't-1' }, status: 200, statusText: 'OK', headers: {}, config }
    }

    await expect(redeemCCLink('tok')).resolves.toEqual({ ticket_id: 't-1' })
    expect(seen[0].method).toBe('post')
    expect(seen[0].url).toBe('/me/cc-link')
    expect(JSON.parse(seen[0].data)).toEqual({ token: 'tok' })
  })
})
