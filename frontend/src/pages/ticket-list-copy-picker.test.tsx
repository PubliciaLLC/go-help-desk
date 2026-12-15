import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// A requester's "Copied to me" picker is offered only where a copy can reach a
// ticket (DESIGN, Ticket CC recipients): the copy switch on and the guest
// position not Off. In Off the server answers the caller's own tickets for
// relation=cc, so the picker would show "My requests" under another name.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
  useRouterState: () => ({ location: { pathname: '/tickets' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { TicketListPage } from './TicketListPage'

function setRole(role: 'staff' | 'user') {
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: 'x@example.com',
      display_name: 'Pat',
      role,
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

let site: Record<string, unknown>

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/site' ? site : [] })) as never)
})

describe('the copy picker on the ticket list', () => {
  it.each([
    ['position Off', { ticket_cc_enabled: true }, false],
    ['copy recipients only', { ticket_cc_enabled: true, guest_cc_enabled: true }, true],
    ['guest submission', { ticket_cc_enabled: true, guest_submission_enabled: true }, true],
    ['copy switch off', { ticket_cc_enabled: false, guest_cc_enabled: true }, false],
  ])('a requester, %s', async (_name, s, shown) => {
    site = s
    setRole('user')
    renderWithQuery(<TicketListPage />)
    if (shown) {
      await screen.findByRole('radio', { name: 'Copied to me' })
    } else {
      await waitFor(() => expect(api.get).toHaveBeenCalledWith('/site'))
      await new Promise(r => setTimeout(r, 50))
      expect(screen.queryByRole('radio', { name: 'Copied to me' })).toBeNull()
    }
  })

  it('staff never see it', async () => {
    site = { ticket_cc_enabled: true, guest_cc_enabled: true }
    setRole('staff')
    renderWithQuery(<TicketListPage />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/site'))
    await new Promise(r => setTimeout(r, 50))
    expect(screen.queryByRole('radio', { name: 'Copied to me' })).toBeNull()
  })
})
