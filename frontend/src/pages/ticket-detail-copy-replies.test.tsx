import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// R3: a reply a copy recipient wrote is labelled by the copy, on every view.
// Staff see the copy's address and never "Customer"; the requester sees "You"
// for the copy who wrote it and "Copy recipient" for the others, and
// never "Unknown user" for a guest copy.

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

const STAFF: User = {
  id: 'u-9', email: 'staff@example.com', display_name: 'Sam Staff', role: 'staff', mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}
const REQUESTER: User = { ...STAFF, id: 'u-5', email: 'copy@example.com', display_name: 'Cora Copy', role: 'user' }

beforeEach(() => {
  useAuthStore.setState({ user: STAFF })
})
afterEach(() => vi.restoreAllMocks())

function serve(user: User, replies: unknown[]) {
  useAuthStore.setState({ user })
  return vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0003', subject: 'Labelled ticket', description: 'x',
          category_id: 'cat-1', priority: 'low', status_id: 'st-new',
          created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === `/tickets/${TICKET_ID}/ccs`) {
      return Promise.resolve({ data: { ccs: [], total: 0 } })
    }
    if (url === `/tickets/${TICKET_ID}/replies`) {
      return Promise.resolve({ data: replies })
    }
    if (url === '/site') {
      return Promise.resolve({ data: { ticket_cc_enabled: true, ticket_cc_attachments_enabled: false } })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

const base = { body_format: 'plain', created_at: '2026-09-21T10:00:00Z' }

describe('the labels of a copy recipient\'s reply', () => {
  it('on the staff view, a copy\'s link reply beside a guest\'s says the address, not "Customer"', async () => {
    serve(STAFF, [
      { ...base, id: 'g', body: 'guest words' },
      { ...base, id: 'c', body: 'copy words', created_at: '2026-09-21T11:00:00Z', copy_recipient: { email: 'two@test.local' } },
    ])
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Copy recipient (two@test.local)')).toBeTruthy()
    expect(screen.getByText('Customer')).toBeTruthy()
    expect(screen.queryByText('Unknown user')).toBeNull()
  })

  it('on the staff view, a signed-in copy\'s reply shows the account name and the copy label', async () => {
    serve(STAFF, [
      { ...base, id: 'c', body: 'signed in words', author_id: 'u-5', author_name: 'Cora Copy',
        copy_recipient: { email: 'cora@test.local' } },
    ])
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Cora Copy · Copy recipient (cora@test.local)')).toBeTruthy()
  })

  it('on the requester\'s view, "You" for the copy who wrote it and "Copy recipient" for the others, never "Unknown user"', async () => {
    serve(REQUESTER, [
      { ...base, id: 'mine', body: 'mine', author_name: 'Cora Copy', copy_recipient: { self: true } },
      { ...base, id: 'other', body: 'theirs', created_at: '2026-09-21T11:00:00Z',
        author_name: 'Unknown user', copy_recipient: { self: false } },
    ])
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Cora Copy · You')).toBeTruthy()
    expect(screen.getByText('Copy recipient')).toBeTruthy()
    expect(screen.queryByText('Another copy recipient')).toBeNull()
    expect(screen.queryByText('Unknown user')).toBeNull()
  })
})
