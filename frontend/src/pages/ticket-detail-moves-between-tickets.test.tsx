import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { api } from '@/api/client'
import * as ticketsApi from '@/api/tickets'
import { useAuthStore } from '@/store/auth'

// The router keeps one page instance when only the ticket id changes (browser
// Back between two linked tickets). Nothing typed or chosen on one ticket may
// still be there on the other, and work in flight stays with its own ticket.

const route = vi.hoisted(() => ({ id: 'tkt-a' }))

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: route.id }),
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: `/tickets/${route.id}` } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

// A plain field with the editor's props, as in ReplyComposer.test.tsx.
vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void; placeholder?: string; disabled?: boolean }) => (
    <textarea value={p.value} onChange={(e) => p.onChange(e.target.value)} placeholder={p.placeholder} disabled={p.disabled} />
  ),
}))

import { TicketDetailPage } from './TicketDetailPage'

const DRAFT = /describe the work performed/i

function ticket(id: string, subject: string) {
  return {
    id, subject, tracking_number: id.toUpperCase(), description: 'x', description_format: 'plain',
    category_id: 'cat-1', priority: 'low', status_id: 'st-new', created_at: '2026-09-20T10:00:00Z', sla: null,
  }
}

const ANSWERS: Record<string, unknown> = {
  '/tickets/tkt-a': ticket('tkt-a', 'Ticket A'),
  '/tickets/tkt-b': ticket('tkt-b', 'Ticket B'),
  '/statuses': [{ id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#888', active: true, ticket_count: 2 }],
  '/site': {},
  '/staff': [],
  '/groups': [{ id: 'g-1', name: 'Network team', active: true }],
}

beforeEach(() => {
  vi.restoreAllMocks()
  route.id = 'tkt-a'
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam Staff', role: 'staff', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => Promise.resolve({ data: ANSWERS[url] ?? [] })) as never)
})

// Opens A, then B, and returns a function that goes back to A. The client keeps
// its cache (renderWithQuery's does not): A must still be cached, or the page
// shows its spinner and the composer unmounts by accident.
async function openAThenB() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const page = () => <QueryClientProvider client={client}><TicketDetailPage /></QueryClientProvider>
  const { rerender } = render(page())
  await screen.findByRole('heading', { name: 'Ticket A' })
  const goTo = async (id: string, subject: string) => {
    route.id = id
    rerender(page())
    await screen.findByRole('heading', { name: subject })
  }
  await goTo('tkt-b', 'Ticket B')
  return () => goTo('tkt-a', 'Ticket A')
}

function fileInput() {
  return document.querySelector('input[type="file"]') as HTMLInputElement
}

describe('moving straight from one ticket to another', () => {
  it('leaves the reply draft, its choices and its files behind', async () => {
    const user = userEvent.setup()
    const back = await openAThenB()
    await user.type(screen.getByPlaceholderText(DRAFT), 'meant for B')
    await user.click(screen.getByRole('checkbox', { name: /internal note/i }))
    await user.upload(fileInput(), new File(['x'], 'b-only.txt', { type: 'text/plain' }))
    await screen.findByText('b-only.txt')

    await back()

    expect(screen.getByPlaceholderText(DRAFT)).toHaveProperty('value', '')
    expect(screen.getByRole('checkbox', { name: /internal note/i })).toHaveProperty('checked', false)
    expect(screen.queryByText('b-only.txt')).toBeNull()
  })

  it('uploads a file to the ticket it was attached on when the page moves during the save', async () => {
    let saved!: () => void
    const add = vi.spyOn(ticketsApi, 'addReply').mockReturnValue(new Promise((r) => { saved = () => r({} as never) }))
    const upload = vi.spyOn(ticketsApi, 'uploadAttachment').mockResolvedValue({} as never)
    const user = userEvent.setup()
    const back = await openAThenB()
    await user.type(screen.getByPlaceholderText(DRAFT), 'meant for B')
    await user.upload(fileInput(), new File(['x'], 'b-only.txt', { type: 'text/plain' }))
    await user.click(screen.getByRole('button', { name: 'Save entry' }))
    await waitFor(() => expect(add).toHaveBeenCalled())

    await back()
    saved()

    await waitFor(() => expect(upload).toHaveBeenCalledTimes(1))
    expect(add.mock.calls[0][0]).toBe('tkt-b')
    expect(upload.mock.calls[0][0]).toBe('tkt-b')
  })

  it('leaves a half-made change in the side panels behind', async () => {
    const user = userEvent.setup()
    const back = await openAThenB()
    await user.click(screen.getByRole('button', { name: 'Group' }))
    await screen.findByRole('option', { name: 'Network team' })
    await user.selectOptions(screen.getByLabelText('Group to assign'), 'g-1')

    await back()

    expect(screen.queryByLabelText('Group to assign')).toBeNull()
    expect(screen.getByLabelText('Staff member to assign')).toHaveProperty('value', '')
  })
})
