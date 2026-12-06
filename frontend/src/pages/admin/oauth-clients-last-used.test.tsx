import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// 1.3.0: a token issued to a client stamps `last_used_at` (migration 000074), so
// an administrator can find an integration nobody uses before revoking it.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/oauth-clients' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { OAuthClientsPage } from './OAuthClientsPage'

const base = { scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z', user_id: 'u-9', groups: [] }
const CLIENTS = [
  { ...base, id: 'c-1', client_id: 'cid-used', name: 'Used', last_used_at: '2026-03-04T12:00:00Z' },
  { ...base, id: 'c-2', client_id: 'cid-never', name: 'Never', last_used_at: null },
  { ...base, id: 'c-3', client_id: 'cid-old', name: 'Old server' },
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
  it('has a Last used column', async () => {
    renderWithQuery(<OAuthClientsPage />)
    expect(await screen.findByRole('columnheader', { name: 'Last used' })).toBeTruthy()
  })

  it('shows the date a client last got a token, and a dash for never', async () => {
    renderWithQuery(<OAuthClientsPage />)
    const used = (await screen.findByText('cid-used')).closest('tr')!
    expect(within(used).getByText(new Date('2026-03-04T12:00:00Z').toLocaleDateString())).toBeTruthy()
    for (const id of ['cid-never', 'cid-old']) {
      const row = screen.getByText(id).closest('tr')!
      // Created is a date; Last used is the dash.
      expect(within(row).getByText('Never used')).toBeTruthy()
    }
  })

  it('the empty row spans every column', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [] } as never)
    renderWithQuery(<OAuthClientsPage />)
    const cell = (await screen.findByText('No OAuth clients yet.')).closest('td')!
    expect(cell.getAttribute('colspan')).toBe('8')
  })
})
