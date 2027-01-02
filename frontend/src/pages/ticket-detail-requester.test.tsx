import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { Ticket } from '@/api/types'

// The Requester line (#444) on the staff ticket page: who the ticket is for,
// the account's name and address or the guest's. Staff and administrators only.

const TICKET_ID = 'tkt-1'

// The route's id, changed by a test to move the same page to another ticket, as
// browser Back and Forward do (the page instance is reused).
const route = vi.hoisted(() => ({ id: 'tkt-1' }))

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: route.id }),
  useNavigate: () => vi.fn(),
  useSearch: () => ({ status: undefined, reporter: undefined }),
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
]

function ticket(over: Partial<Ticket>): Ticket {
  return {
    id: TICKET_ID,
    tracking_number: 'TKT-0001',
    subject: 'Printer is on fire',
    description: 'Literally.',
    description_format: 'plain',
    category_id: 'cat-1',
    priority: 'high',
    status_id: 'st-new',
    created_at: '2026-09-20T10:00:00Z',
    ...over,
  }
}

function mockApi(t: Ticket) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) return Promise.resolve({ data: t })
    if (url === '/statuses') return Promise.resolve({ data: STATUSES })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

function signIn(role: 'staff' | 'admin' | 'user') {
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: 'someone@example.com',
      display_name: 'Someone',
      role,
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

const LINE = '[data-testid="requester-line"]'

beforeEach(() => {
  vi.restoreAllMocks()
  route.id = TICKET_ID
})

describe('the Requester line on the ticket page', () => {
  it.each(['staff', 'admin'] as const)('shows %s the requester\'s name and address', async (role) => {
    signIn(role)
    mockApi(ticket({ requester: { name: 'Ada Lovelace', email: 'ada@example.com' } }))
    renderWithQuery(<TicketDetailPage />)

    await waitFor(() => expect(document.querySelector(LINE)).not.toBeNull())
    const line = document.querySelector(LINE)!.textContent!
    expect(line).toContain('Requester')
    expect(line).toContain('Ada Lovelace')
    expect(line).toContain('ada@example.com')
  })

  it('shows a guest requester the same way', async () => {
    signIn('staff')
    mockApi(ticket({ guest_email: 'g@example.com', requester: { name: 'Guest Gail', email: 'g@example.com' } }))
    renderWithQuery(<TicketDetailPage />)

    await waitFor(() => expect(document.querySelector(LINE)).not.toBeNull())
    expect(document.querySelector(LINE)!.textContent).toContain('Guest Gail')
  })

  it('says so when the server could not name the requester', async () => {
    signIn('staff')
    mockApi(ticket({}))
    renderWithQuery(<TicketDetailPage />)

    await waitFor(() => expect(document.querySelector(LINE)).not.toBeNull())
    expect(document.querySelector(LINE)!.textContent).toMatch(/unknown/i)
  })

  it('is not shown to a requester, whatever the response carries', async () => {
    signIn('user')
    mockApi(ticket({ requester: { name: 'Ada Lovelace', email: 'ada@example.com' } }))
    renderWithQuery(<TicketDetailPage />)

    await screen.findByText('Printer is on fire')
    expect(document.querySelector(LINE)).toBeNull()
    expect(document.body.textContent).not.toContain('Requester')
  })
})

// #857: staff and administrators get a Change button on the Requester line; a
// requester does not, and the API would refuse a requester anyway.
describe('changing the requester from the ticket page (#857)', () => {
  it.each(['staff', 'admin'] as const)('%s sees the Change requester button on the line', async (role) => {
    signIn(role)
    mockApi(ticket({ requester: { name: 'Ada Lovelace', email: 'ada@example.com' } }))
    renderWithQuery(<TicketDetailPage />)

    await waitFor(() => expect(document.querySelector(LINE)).not.toBeNull())
    expect(within(document.querySelector(LINE) as HTMLElement).getByRole('button', { name: 'Change requester' })).toBeTruthy()
  })

  it('gives a requester no Change button', async () => {
    signIn('user')
    mockApi(ticket({ requester: { name: 'Ada Lovelace', email: 'ada@example.com' } }))
    renderWithQuery(<TicketDetailPage />)

    await screen.findByText('Printer is on fire')
    expect(screen.queryByRole('button', { name: 'Change requester' })).toBeNull()
  })

  // A scoped staff member who reported the ticket moves the requester off
  // themselves: the read after the change answers 404. The page says so, instead
  // of "Ticket not found.", and the message takes focus.
  it('says the ticket can no longer be opened after a change that moved it off the caller', async () => {
    signIn('staff')
    let gone = false
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET_ID}`) {
        return gone
          ? Promise.reject({ isAxiosError: true, response: { status: 404, data: { error: { code: 'not_found', message: 'not found' } } } })
          : Promise.resolve({ data: ticket({ requester: { name: 'Sam Staff', email: 'someone@example.com' } }) })
      }
      if (url === '/statuses') return Promise.resolve({ data: STATUSES })
      if (url === '/site') return Promise.resolve({ data: {} })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    vi.spyOn(api, 'put').mockImplementation((() => {
      gone = true
      return Promise.resolve({ data: ticket({}) })
    }) as never)
    const user = userEvent.setup()
    renderWithQuery(<TicketDetailPage />)

    await user.click(await screen.findByRole('button', { name: 'Change requester' }))
    const dialog = screen.getByRole('dialog', { name: 'Change requester' })
    await user.click(within(dialog).getByRole('radio', { name: 'Me' }))
    await user.click(within(dialog).getByRole('button', { name: 'Change requester' }))

    const notice = await screen.findByText('The requester was changed. You can no longer open this ticket.')
    expect(notice.getAttribute('role')).toBe('status')
    expect(screen.queryByText('Ticket not found.')).toBeNull()
    await waitFor(() => expect(document.activeElement).toBe(notice))
    expect(screen.getByRole('link', { name: 'Back to the ticket list' }).getAttribute('href')).toBe('/tickets')
  })

  it('does not show a notice for one ticket on another after the page moves to it', async () => {
    signIn('staff')
    let gone = false
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET_ID}`) {
        return gone
          ? Promise.reject({ isAxiosError: true, response: { status: 404, data: { error: { code: 'not_found', message: 'nf' } } } })
          : Promise.resolve({ data: ticket({ requester: { name: 'Sam Staff', email: 'someone@example.com' } }) })
      }
      if (url === '/tickets/tkt-2') return Promise.resolve({ data: ticket({ id: 'tkt-2', subject: 'The second ticket' }) })
      if (url === '/statuses') return Promise.resolve({ data: STATUSES })
      if (url === '/site') return Promise.resolve({ data: {} })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    vi.spyOn(api, 'put').mockImplementation((() => {
      gone = true
      return Promise.resolve({ data: ticket({}) })
    }) as never)
    const user = userEvent.setup()
    const { rerender } = renderWithQuery(<TicketDetailPage />)

    await user.click(await screen.findByRole('button', { name: 'Change requester' }))
    const dialog = screen.getByRole('dialog', { name: 'Change requester' })
    await user.click(within(dialog).getByRole('radio', { name: 'Me' }))
    await user.click(within(dialog).getByRole('button', { name: 'Change requester' }))
    await screen.findByText('The requester was changed. You can no longer open this ticket.')

    // Back to another ticket, on the same page instance.
    route.id = 'tkt-2'
    rerender(<TicketDetailPage />)
    expect(await screen.findByText('The second ticket')).toBeTruthy()
    expect(screen.queryByText('The requester was changed. You can no longer open this ticket.')).toBeNull()
  })

  // A ticket query that answers 404 is not retried: the notice (or "Ticket not
  // found.") shows at once, not after a second request. The page's own query
  // decides this, whatever the application's default retry is.
  it('asks once for a ticket that answers 404, and does not retry it', async () => {
    signIn('staff')
    const get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET_ID}`) {
        return Promise.reject({ isAxiosError: true, response: { status: 404, data: { error: { code: 'not_found', message: 'nf' } } } })
      }
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    // The application's default: one retry, as App.tsx sets it.
    const client = new QueryClient({ defaultOptions: { queries: { retry: 1, gcTime: 0 } } })
    render(<QueryClientProvider client={client}><TicketDetailPage /></QueryClientProvider>)

    expect(await screen.findByText('Ticket not found.', {}, { timeout: 3000 })).toBeTruthy()
    const ticketCalls = get.mock.calls.filter((c) => c[0] === `/tickets/${TICKET_ID}`).length
    expect(ticketCalls).toBe(1)
  })
})
