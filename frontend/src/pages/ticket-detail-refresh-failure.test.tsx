import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// One failed background refresh used to replace the whole page with an error,
// and the reply being typed went with it.

const TICKET_ID = 'tkt-1'

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: TICKET_ID }),
  useRouterState: () => ({ location: { pathname: `/tickets/${TICKET_ID}` } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="draft" value={p.value} onChange={(e) => p.onChange(e.target.value)} />
  ),
}))

import { TicketDetailPage } from './TicketDetailPage'

const STATUSES = [
  { id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#888', active: true, ticket_count: 1 },
  { id: 'st-closed', name: 'Closed', kind: 'system', sort_order: 3, color: '#999', active: true, ticket_count: 1 },
]

let statusId: string
let ccs: unknown[]
let refuse: number | undefined

function signIn(role: 'staff' | 'user') {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Sam', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

beforeEach(() => {
  vi.restoreAllMocks()
  statusId = 'st-new'
  ccs = []
  refuse = undefined
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      if (refuse) {
        return Promise.reject(new AxiosError('failed', String(refuse), undefined, undefined, {
          status: refuse, data: {}, statusText: '', headers: {},
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
          config: {} as any,
        }))
      }
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0001', subject: 'Printer is on fire', description: 'x',
          category_id: 'cat-1', priority: 'high', status_id: statusId, created_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === `/tickets/${TICKET_ID}/ccs`) return Promise.resolve({ data: { ccs, total: ccs.length } })
    if (url === '/statuses') return Promise.resolve({ data: STATUSES })
    if (url === '/site') return Promise.resolve({ data: { ticket_cc_enabled: true } })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})

describe('a background refresh that fails', () => {
  it('keeps the page and the reply being typed, and says so', async () => {
    signIn('staff')
    const { queryClient } = renderWithQuery(<TicketDetailPage />)
    await userEvent.type(await screen.findByLabelText('draft'), 'half a reply')

    refuse = 503
    void queryClient.invalidateQueries({ queryKey: ['ticket', TICKET_ID] })

    // The page's own one retry comes first, about a second later.
    expect(await screen.findByText(/could not be refreshed/, undefined, { timeout: 4000 })).toBeTruthy()
    expect((screen.getByLabelText('draft') as HTMLTextAreaElement).value).toBe('half a reply')
  })

  it('still gives way to "Ticket not found." when the answer is a 404', async () => {
    signIn('staff')
    const { queryClient } = renderWithQuery(<TicketDetailPage />)
    await screen.findByLabelText('draft')

    refuse = 404
    void queryClient.invalidateQueries({ queryKey: ['ticket', TICKET_ID] })
    expect(await screen.findByText('Ticket not found.')).toBeTruthy()
    expect(screen.queryByLabelText('draft')).toBeNull()
  })
})

describe('what a person who is not staff is shown', () => {
  it('offers a copy no follow-up on a closed ticket, which the server would refuse', async () => {
    signIn('user')
    statusId = 'st-closed'
    ccs = [{ id: 'c-self', email: 'x@example.com', self: true, access: 'reply' }]
    renderWithQuery(<TicketDetailPage />)

    await screen.findByText('You were copied on this ticket')
    await waitFor(() => expect(screen.getByRole('note').textContent).toBe('This ticket is closed and read-only.'))
    expect(screen.queryByRole('button', { name: 'Create follow-up' })).toBeNull()
  })

  it('shows a requester no Tags card, and staff the card', async () => {
    signIn('user')
    const { unmount } = renderWithQuery(<TicketDetailPage />)
    await screen.findByText('Printer is on fire')
    expect(screen.queryByText('Tags')).toBeNull()
    unmount()

    signIn('staff')
    renderWithQuery(<TicketDetailPage />)
    expect(await screen.findByText('Tags')).toBeTruthy()
  })
})
