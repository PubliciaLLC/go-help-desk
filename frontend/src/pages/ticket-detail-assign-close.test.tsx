import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Assigning a person or a group from the picker, clearing the assignment, and
// who is offered Close. "Assign to me" has its own file.

const TICKET_ID = 'tkt-1'

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: TICKET_ID }),
  useRouterState: () => ({ location: { pathname: `/tickets/${TICKET_ID}` } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { TicketDetailPage } from './TicketDetailPage'

const status = (id: string, name: string, order: number) =>
  ({ id, name, kind: 'system', sort_order: order, color: '#888', active: true, ticket_count: 1 })
const STATUSES = [status('st-new', 'New', 1), status('st-resolved', 'Resolved', 2), status('st-closed', 'Closed', 3)]
const STAFF = [
  { id: 'u-2', display_name: 'Riley', assignable: true },
  { id: 'u-3', display_name: 'Suspended Sue', assignable: false },
]
const GROUPS = [
  { id: 'g-1', name: 'Network', description: '', active: true },
  { id: 'g-2', name: 'Old Team', description: '', active: false },
]

type Role = 'user' | 'staff' | 'admin'

async function renderTicket(role: Role, extra: Record<string, unknown> = {}) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  const data: Record<string, unknown> = {
    [`/tickets/${TICKET_ID}`]: {
      id: TICKET_ID, tracking_number: 'TKT-0001', subject: 'Printer is on fire', description: 'Literally.',
      category_id: 'cat-1', priority: 'high', status_id: 'st-new', sla: null,
      created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', ...extra,
    },
    '/statuses': STATUSES, '/staff': STAFF, '/groups': GROUPS, '/site': {},
  }
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(api, 'get').mockImplementation(((url: string) => Promise.resolve({ data: data[url] ?? [] })) as any)
  renderWithQuery(<TicketDetailPage />)
  await screen.findByRole('heading', { name: 'Printer is on fire' })
  // The statuses decide which buttons there are; wait for them.
  await waitFor(() => expect(screen.queryByText('…')).toBeNull())
}

/** The body of the one PATCH the page sent, as it goes over the wire. */
async function sentPatch(patch: ReturnType<typeof spyOnPatch>) {
  await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
  expect(patch.mock.calls[0][0]).toBe(`/tickets/${TICKET_ID}`)
  return JSON.parse(JSON.stringify(patch.mock.calls[0][1]))
}
const spyOnPatch = () => vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })

beforeEach(() => { vi.restoreAllMocks() })

describe('assigning from the picker', () => {
  it('sends the person, and offers only people who can be given work', async () => {
    await renderTicket('staff')
    const patch = spyOnPatch()
    const picker = screen.getByRole('combobox', { name: 'Staff member to assign' })
    await within(picker).findByRole('option', { name: 'Riley' })
    expect(within(picker).queryByRole('option', { name: 'Suspended Sue' })).toBeNull()

    await userEvent.selectOptions(picker, 'u-2')
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))
    expect(await sentPatch(patch)).toEqual({ assignee_user_id: 'u-2' })
  })

  it('sends the group, and offers only active groups', async () => {
    await renderTicket('staff')
    const patch = spyOnPatch()
    await userEvent.click(screen.getByRole('button', { name: 'Group' }))
    const picker = screen.getByRole('combobox', { name: 'Group to assign' })
    await within(picker).findByRole('option', { name: 'Network' })
    expect(within(picker).queryByRole('option', { name: /Old Team/ })).toBeNull()

    await userEvent.selectOptions(picker, 'g-1')
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))
    expect(await sentPatch(patch)).toEqual({ assignee_group_id: 'g-1' })
  })

  it('clears the assignment by saying so', async () => {
    await renderTicket('staff', { assignee_user_id: 'u-2' })
    const patch = spyOnPatch()
    await userEvent.click(screen.getByRole('button', { name: 'Clear assignment' }))
    // Not an empty body: the server reads that as "leave it alone".
    expect(await sentPatch(patch)).toEqual({ clear_assignee: true })
  })
})

describe('Close Ticket', () => {
  const close = () => screen.queryByRole('button', { name: 'Close Ticket' })

  it('closes a resolved ticket for an administrator', async () => {
    await renderTicket('admin', { status_id: 'st-resolved' })
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    await userEvent.click(close()!)
    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    expect(post.mock.calls[0][0]).toBe(`/tickets/${TICKET_ID}/close`)
  })

  it.each<[string, Role, string]>([
    ['staff', 'staff', 'st-resolved'],
    ['the requester', 'user', 'st-resolved'],
    ['an administrator before it is resolved', 'admin', 'st-new'],
  ])('is not offered to %s', async (_who, role, status_id) => {
    await renderTicket(role, { status_id })
    expect(close()).toBeNull()
  })
})
