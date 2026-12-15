import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Required to resolve (#603, B3): the server refuses a resolve while a field the
// place requires is empty, and names it. The page shows those words as they are,
// on the Mark Resolved button and on the status picker alike, and the ticket
// stays as it was.

const TICKET_ID = 'tkt-1'
const WORDS = 'custom fields are required to resolve this ticket: "Fix", "Root cause"'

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

const STATUSES = [
  { id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#888', active: true, ticket_count: 1 },
  { id: 'st-resolved', name: 'Resolved', kind: 'system', sort_order: 2, color: '#4caf50', active: true, ticket_count: 0 },
]

function refusal() {
  return new AxiosError('failed', '400', undefined, undefined, {
    status: 400,
    data: { error: { code: 'bad_request', message: WORDS } },
    statusText: '',
    headers: {},
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    config: {} as any,
  })
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'staff@example.com', display_name: 'Sam', role: 'staff', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0001', subject: 'Printer is on fire', description: 'x',
          category_id: 'cat-1', priority: 'high', status_id: 'st-new',
          created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === '/statuses') return Promise.resolve({ data: STATUSES })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})

describe('a resolve the server refuses for a missing field', () => {
  it('shows the server\'s words after Mark Resolved', async () => {
    vi.spyOn(api, 'post').mockRejectedValue(refusal())
    renderWithQuery(<TicketDetailPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Mark Resolved' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain(WORDS)
  })

  it('shows them after the status picker is moved to Resolved', async () => {
    vi.spyOn(api, 'patch').mockRejectedValue(refusal())
    renderWithQuery(<TicketDetailPage />)
    const select = await screen.findByRole('combobox', { name: 'Ticket status' })
    await waitFor(() => expect(select.querySelectorAll('option').length).toBeGreaterThan(1))
    await userEvent.selectOptions(select, 'st-resolved')
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain(WORDS)
  })
})
