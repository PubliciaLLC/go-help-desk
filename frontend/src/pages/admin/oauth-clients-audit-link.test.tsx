import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/oauth-clients' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, hash, children, ...rest }: any) => (
    <a
      href={`${to}${search ? `?${new URLSearchParams(search)}` : ''}${hash ? `#${hash}` : ''}`}
      {...rest}
    >
      {children}
    </a>
  ),
}))

import { OAuthClientsPage } from './OAuthClientsPage'

// 1.3.0: every audit entry names the OAuth client that wrote it, by its row id
// (not the public client_id), so a client can answer "what did this do?".

const base = { scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z', user_id: 'u-9', groups: [] }
const CLIENTS = [
  { ...base, id: 'row-1', client_id: 'public-1', name: 'Sync' },
  { ...base, id: 'row-2', client_id: 'public-2', name: 'Bridge' },
]

beforeEach(() => {
  useAuthStore.setState({
    user: { id: 'u-0', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/oauth-clients' ? CLIENTS : [] })) as never)
})
afterEach(() => vi.restoreAllMocks())

describe('the OAuth clients list', () => {
  it('links each client to the audit log filtered by its row id', async () => {
    renderWithQuery(<OAuthClientsPage />)
    for (const [clientID, rowID] of [['public-1', 'row-1'], ['public-2', 'row-2']]) {
      const row = (await screen.findByText(clientID)).closest('tr')!
      const link = within(row).getByRole('link', { name: /what this client did/i })
      expect(link.getAttribute('href')).toBe(`/admin/audit?credential_id=${rowID}`)
    }
  })

  it('gives each row the anchor an audit chip links to', async () => {
    renderWithQuery(<OAuthClientsPage />)
    const row = (await screen.findByText('public-1')).closest('tr')!
    expect(row.id).toBe('client-row-1')
  })
})
