import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { AdminConnectionView } from '@/api/types'

// The org-wide view on its own; settings-mcp-connections.test.tsx drives it
// through the settings page.

vi.mock('@tanstack/react-router', () => ({
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ children, ...rest }: any) => <a href="/x" {...rest}>{children}</a>,
}))

import { ConnectedAppsOrgSection } from './ConnectedAppsOrgSection'

const APP = '11111111-1111-4111-8111-111111111111'
const row: AdminConnectionView = {
  id: '00000000-0000-4000-8000-000000000001', client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read'], created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
  app_id: APP, software_id: null, software_version: null,
  owner: { id: '33333333-3333-4333-8333-333333333333', display_name: 'Rita', email: 'rita@example.com', role: 'user' },
}

afterEach(() => vi.restoreAllMocks())

describe('ConnectedAppsOrgSection', () => {
  it('names the app by its own id when it disconnects everyone, and by nothing else', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row], headers: { 'x-total-count': '1' } } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 1 } } as never)
    renderWithQuery(<ConnectedAppsOrgSection />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect everyone from Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Disconnect everyone' }))
    await waitFor(() => expect(del).toHaveBeenCalledTimes(1))
    expect(del).toHaveBeenCalledWith('/admin/connections', { params: { client: APP } })
  })

  it('offers no such button for an app with no id', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [{ ...row, app_id: undefined }], headers: { 'x-total-count': '1' } } as never)
    renderWithQuery(<ConnectedAppsOrgSection />)
    await screen.findByText('Claude')
    expect(screen.queryByRole('button', { name: /Disconnect everyone/ })).toBeNull()
  })

  it('disconnects every connection of every app from one button, with no app named', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row], headers: { 'x-total-count': '1' } } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 1 } } as never)
    renderWithQuery(<ConnectedAppsOrgSection />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect all connections' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/ends all 1 connection of every app/)).toBeTruthy()
    // The unscoped delete writes one all_connections_revoked entry, not one per connection.
    expect(within(dialog).getByText(/recorded in the audit log as one entry/)).toBeTruthy()
    expect(within(dialog).queryByText(/Each is recorded/)).toBeNull()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect all' }))
    await waitFor(() => expect(del).toHaveBeenCalledTimes(1))
    // The unscoped call: a missing ?client= is what the server reads as every app.
    expect(del).toHaveBeenCalledWith('/admin/connections')
  })

  it('sends nothing when the dialog is cancelled', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [row], headers: { 'x-total-count': '1' } } as never)
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 1 } } as never)
    renderWithQuery(<ConnectedAppsOrgSection />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect all connections' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    expect(del).not.toHaveBeenCalled()
  })

  it('offers no disconnect-all button when nobody is connected', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '0' } } as never)
    renderWithQuery(<ConnectedAppsOrgSection />)
    await screen.findByText('No apps are connected.')
    expect(screen.queryByRole('button', { name: 'Disconnect all connections' })).toBeNull()
  })
})
