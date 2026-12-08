import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// WP-22: a person copied on a ticket (a user-role copy here) reads it through
// the copy's tier. A read-only copy gets no reply composer and is told so; a
// copy that may reply keeps it.

const TICKET_ID = 'tkt-1'

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: TICKET_ID }),
  useRouterState: () => ({ location: { pathname: `/tickets/${TICKET_ID}` } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { TicketDetailPage } from './TicketDetailPage'

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-5', email: 'copy@example.com', display_name: 'Cora Copy', role: 'user', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => vi.restoreAllMocks())

function serve(access: 'read' | 'reply') {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0002', subject: 'Copied ticket', description: 'x',
          category_id: 'cat-1', priority: 'low', status_id: 'st-new',
          created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === `/tickets/${TICKET_ID}/ccs`) {
      return Promise.resolve({
        data: { ccs: [{ id: 'c-self', email: 'copy@example.com', self: true, access }], total: 1 },
      })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the ticket page for a copy', () => {
  it('gives a read-only copy no reply composer, and says why', async () => {
    serve('read')
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Copied ticket')).toBeTruthy()
    expect(await screen.findByText('You were copied on this ticket')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Send reply' })).toBeNull()
  })

  it('keeps the reply composer for a copy that may reply', async () => {
    serve('reply')
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Send reply' })).toBeTruthy()
  })
})
