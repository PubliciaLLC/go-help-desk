import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// WP-22: a person copied on a ticket (a user-role copy here) reads it through
// the copy's tier. A read-only copy gets no reply composer and is told so; a
// copy that may reply keeps it.
//
// G7 r1 (S1, S2): with copies off, a requester sees no Copied on card and no
// error from a list they may not read; a staff member copied outside their
// scope gets the requester's side of the page, with no staff controls.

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

const BASE_USER: User = {
  id: 'u-5', email: 'copy@example.com', display_name: 'Cora Copy', role: 'user', mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

beforeEach(() => {
  useAuthStore.setState({ user: BASE_USER })
})
afterEach(() => vi.restoreAllMocks())

interface ServeOpts {
  access?: 'read' | 'reply' | 'reply_notes'
  // The replies the server answers for the ticket.
  replies?: unknown[]
  // The copy list the server answers. Default: the viewer's own copy row.
  ccs?: unknown[]
  ccsOn?: boolean
  // ticket_cc_attachments_enabled on /site: whether a copy may upload.
  uploadsOn?: boolean
}

function serve(opts: ServeOpts = {}) {
  const ccs = opts.ccs ?? [{ id: 'c-self', email: 'copy@example.com', self: true, access: opts.access ?? 'reply' }]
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
      return Promise.resolve({ data: { ccs, total: ccs.length } })
    }
    if (url === `/tickets/${TICKET_ID}/replies`) {
      return Promise.resolve({ data: opts.replies ?? [] })
    }
    if (url === '/site') {
      return Promise.resolve({
        data: { ticket_cc_enabled: opts.ccsOn ?? true, ticket_cc_attachments_enabled: opts.uploadsOn ?? false },
      })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the ticket page for a copy', () => {
  it('gives a read-only copy no reply composer, and says why', async () => {
    serve({ access: 'read' })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Copied ticket')).toBeTruthy()
    expect(await screen.findByText('You were copied on this ticket')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Send reply' })).toBeNull()
  })

  it('keeps the reply composer for a copy that may reply', async () => {
    serve({ access: 'reply' })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Send reply' })).toBeTruthy()
  })
})

describe('the ticket page with copy recipients switched off', () => {
  it('shows a requester no Copied on card, no alert, and does not ask for the list', async () => {
    const get = serve({ ccsOn: false })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Copied ticket')).toBeTruthy()
    expect(screen.queryByText('Copied on')).toBeNull()
    expect(screen.queryByText('Could not load who is copied.')).toBeNull()
    expect(screen.queryByRole('textbox', { name: /add an email/i })).toBeNull()
    expect(get).not.toHaveBeenCalledWith(`/tickets/${TICKET_ID}/ccs`)
  })

  it('still shows staff the list to clear, with no add form', async () => {
    useAuthStore.setState({ user: { ...BASE_USER, role: 'staff' } })
    serve({ ccsOn: false, ccs: [{ id: 'c-1', email: 'old@example.com', added_by: 'staff', access: 'reply' }] })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('old@example.com')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Remove old@example.com' })).toBeTruthy()
    expect(screen.queryByText('Add an email address')).toBeNull()
  })
})

describe('a staff member copied outside their scope', () => {
  beforeEach(() => {
    useAuthStore.setState({ user: { ...BASE_USER, id: 'u-9', email: 'staff@example.com', display_name: 'Sam Staff', role: 'staff' } })
  })

  it('gets the copy\'s page, with no staff controls', async () => {
    serve({
      access: 'reply',
      ccs: [{ id: 'c-self', email: 'staff@example.com', self: true, access: 'reply' }],
    })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('You were copied on this ticket')).toBeTruthy()
    expect(screen.queryByRole('combobox', { name: 'Ticket status' })).toBeNull()
    expect(screen.queryByText('Assignee')).toBeNull()
    expect(screen.queryByText('Add work log entry')).toBeNull()
    expect(screen.queryByText('Insert canned response')).toBeNull()
    expect(screen.queryByText('Followers')).toBeNull()
    expect(screen.getByRole('button', { name: 'Send reply' })).toBeTruthy()
  })
})

// G7 r2 (S1): the composer's copy note counts the copies that will be mailed,
// so it shows only while copy recipients are on.
describe('the composer copy note on the ticket page', () => {
  const twoCopies = [
    { id: 'c-1', email: 'one@example.com', added_by: 'staff', access: 'reply' },
    { id: 'c-2', email: 'two@example.com', added_by: 'staff', access: 'reply' },
  ]

  beforeEach(() => {
    useAuthStore.setState({ user: { ...BASE_USER, role: 'staff' } })
  })

  it('tells staff how many copies will be emailed when copies are on', async () => {
    serve({ ccsOn: true, ccs: twoCopies })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Save entry' })).toBeTruthy()
    expect(
      await screen.findByText('2 people are copied on this ticket and will be emailed this reply.'),
    ).toBeTruthy()
  })

  it('says nothing about mailing copies while copies are off', async () => {
    serve({ ccsOn: false, ccs: twoCopies })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Save entry' })).toBeTruthy()
    expect(screen.queryByText(/will be emailed this reply/)).toBeNull()
  })
})

// S4: a copy at reply_notes reads the internal notes, and the server marks each
// reply internal, so the page labels a note as one. A copy at reply reads none.
describe('internal notes on a copy\'s ticket page', () => {
  const replies = [
    { id: 'r-pub', author_name: 'Sam Staff', body: 'Public answer', body_format: 'plain', created_at: '2026-09-21T10:00:00Z', internal: false },
    { id: 'r-note', author_name: 'Sam Staff', body: 'Private note', body_format: 'plain', created_at: '2026-09-21T11:00:00Z', internal: true },
  ]

  it('marks a note a copy at reply_notes can read as an internal note', async () => {
    serve({ access: 'reply_notes', replies })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Private note')).toBeTruthy()
    expect(screen.getAllByText('Internal note')).toHaveLength(1)
    expect(screen.getByText('Public answer')).toBeTruthy()
  })
})

// SF-A: a copy's signed-in upload follows ticket_cc_attachments_enabled (the
// server answers 404 while it is off), so the composer offers Add files only
// to a copy while it is on. The reporter keeps the control either way.
describe('the upload control on the ticket page', () => {
  it('offers a reply-tier copy no Add files while copy uploads are off, and keeps the reply', async () => {
    serve({ access: 'reply', uploadsOn: false })
    renderWithQuery(<TicketDetailPage />)

    // The copy list loads after the composer first renders; wait for the copy's
    // banner so the answer is the copy's, not the pre-load one.
    expect(await screen.findByText('You were copied on this ticket')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Send reply' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Add files' })).toBeNull()
  })

  it('offers a reply-tier copy Add files while copy uploads are on', async () => {
    serve({ access: 'reply', uploadsOn: true })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Add files' })).toBeTruthy()
  })

  it('keeps Add files for the reporter while copy uploads are off', async () => {
    serve({ ccs: [], uploadsOn: false })
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByRole('button', { name: 'Add files' })).toBeTruthy()
  })
})
