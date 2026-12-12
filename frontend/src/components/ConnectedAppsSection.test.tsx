import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { ConnectionView } from '@/api/types'
import { ConnectedAppsSection } from './ConnectedAppsSection'

// The section on its own; pages/account-connected-apps.test.tsx drives it through
// the Account page.

const A = '11111111-1111-4111-8111-111111111111'
const row: ConnectionView = {
  id: A, client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' }, scopes: ['tickets:read'],
  created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
}
const base = { id: 'u-1', email: 'a@example.com', display_name: 'A', role: 'user' as const, mfa_enabled: false, created_at: '', updated_at: '' }

beforeEach(() => useAuthStore.setState({ user: { ...base, connections_enabled: true, mcp_url: 'https://help.example/mcp' } }))
afterEach(() => vi.restoreAllMocks())

describe('ConnectedAppsSection', () => {
  it('is nothing when connecting is off and nothing is held', async () => {
    useAuthStore.setState({ user: { ...base, connections_enabled: false } })
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [] } as never)
    const { container } = renderWithQuery(<ConnectedAppsSection />)
    await waitFor(() => expect(get).toHaveBeenCalledWith('/me/connections'))
    expect(container.textContent).toBe('')
  })

  it('disconnects one by its id after asking', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row] } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<ConnectedAppsSection />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/me/connections/${A}`))
  })

  it('disconnects all with no id', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row] } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 1 } } as never)
    renderWithQuery(<ConnectedAppsSection />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect all apps' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Disconnect all' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/connections'))
  })
})
