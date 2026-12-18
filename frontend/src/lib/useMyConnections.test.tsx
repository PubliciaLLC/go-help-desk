import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { ConnectionView } from '@/api/types'
import { useMyConnections } from './useMyConnections'

// The one rule for "does this person have anything to do with connected apps":
// the feature is on, or an app is held. A failed read is not, by itself.

const held: ConnectionView = {
  id: '11111111-1111-4111-8111-111111111111', client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read'], created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
}
const base = { id: 'u-1', email: 'a@example.com', display_name: 'A', role: 'user' as const, mfa_enabled: false, created_at: '', updated_at: '' }

function wrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  return ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
}

beforeEach(() => useAuthStore.setState({ user: { ...base } }))
afterEach(() => vi.restoreAllMocks())

describe('useMyConnections', () => {
  it.each([
    ['on, none held', { connections_enabled: true }, [], true],
    ['off, one held', { connections_enabled: false }, [held], true],
    ['absent, one held', {}, [held], true],
    ['off, none held', { connections_enabled: false }, [], false],
    ['absent, none held', {}, [], false],
  ])('involved when %s', async (_n, user, list, involved) => {
    useAuthStore.setState({ user: { ...base, ...user } })
    vi.spyOn(api, 'get').mockResolvedValue({ data: list } as never)
    const { result } = renderHook(() => useMyConnections(), { wrapper: wrapper() })
    await waitFor(() => expect(result.current.query.isSuccess).toBe(true))
    expect(result.current.involved).toBe(involved)
    expect(result.current.list).toEqual(list)
  })

  it('a list that cannot be read does not make an off feature involved', async () => {
    useAuthStore.setState({ user: { ...base, connections_enabled: false } })
    vi.spyOn(api, 'get').mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useMyConnections(), { wrapper: wrapper() })
    await waitFor(() => expect(result.current.query.isError).toBe(true))
    expect(result.current.involved).toBe(false)
  })

  it('passes the address on, and asks nothing with nobody signed in', async () => {
    useAuthStore.setState({ user: null })
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [] } as never)
    const { result } = renderHook(() => useMyConnections(), { wrapper: wrapper() })
    expect(result.current.mcpUrl).toBeUndefined()
    expect(get).not.toHaveBeenCalled()
  })
})
