import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// A read that failed is not an empty answer: staff took a ticket whose replies
// could not be loaded for one nobody had answered.

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: 't' }),
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/tickets/t' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { TicketDetailPage } from './TicketDetailPage'
import { NewTicketPage } from './NewTicketPage'
import { GuestTicketPage } from './GuestTicketPage'

let failing: string

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Sam', role: 'staff', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === failing) {
      return Promise.reject({ isAxiosError: true, response: { status: 500, data: { error: { message: 'internal error' } } } })
    }
    if (url === '/tickets/t') {
      return Promise.resolve({
        data: {
          id: 't', tracking_number: 'TKT-0001', subject: 'Printer', description: 'x', category_id: 'c',
          priority: 'high', status_id: 's', created_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === '/site') return Promise.resolve({ data: { guest_submission_enabled: true } })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})

describe.each([
  ['the replies', '/tickets/t/replies', TicketDetailPage, 'No activity yet.'],
  ['the attachments', '/tickets/t/attachments', TicketDetailPage, null],
  ['the links', '/tickets/t/links', TicketDetailPage, 'No linked tickets'],
  ['the categories', '/categories', NewTicketPage, null],
  ['the categories', '/categories', GuestTicketPage, null],
] as const)('%s (%s)', (what, url, Page, emptyText) => {
  it('says they could not be loaded, not that there are none, and tries again', async () => {
    failing = url
    renderWithQuery(<Page />)
    expect((await screen.findByText(new RegExp(`Could not load ${what}\\.`))).textContent).toContain('internal error')
    if (emptyText) expect(screen.queryByText(emptyText)).toBeNull()

    failing = ''
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(screen.queryByText(/Could not load/)).toBeNull())
    if (emptyText) expect(await screen.findByText(emptyText)).toBeTruthy()
  })
})
