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
})
