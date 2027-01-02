import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// S-4: an archived group is never newly picked. The ticket page's group picker
// offers active groups only; the group the ticket holds, when archived, is
// named "(archived)" where it is shown.

const TICKET_ID = 'tkt-arch'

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

const ADMIN: User = {
  id: 'u-admin', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

const GROUPS = [
  { id: 'g-1', name: 'Service Desk', description: '', active: true },
  { id: 'g-2', name: 'Tier 2', description: '', active: false },
]

beforeEach(() => {
  useAuthStore.setState({ user: ADMIN })
})
afterEach(() => vi.restoreAllMocks())

function serve(assigneeGroupId: string) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0009', subject: 'Held by an archived group', description: 'x',
          category_id: 'cat-1', priority: 'low', status_id: 'st-new', assignee_group_id: assigneeGroupId,
          created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', sla: null,
        },
      })
    }
    if (url === '/groups') return Promise.resolve({ data: GROUPS })
    if (url === '/staff') return Promise.resolve({ data: [{ id: 'u-admin', display_name: 'An Admin', assignable: true }] })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the ticket page group picker', () => {
  it('names the archived group the ticket holds', async () => {
    serve('g-2')
    renderWithQuery(<TicketDetailPage />)

    expect(await screen.findByText('Tier 2 (archived)')).toBeTruthy()
  })

  it('offers active groups only', async () => {
    serve('g-2')
    const user = userEvent.setup()
    renderWithQuery(<TicketDetailPage />)

    await user.click(await screen.findByRole('button', { name: 'Group' }))
    const picker = await screen.findByRole('combobox', { name: 'Group to assign' })
    const options = within(picker).getAllByRole('option').map((o) => o.textContent)
    expect(options).toEqual(['Select group…', 'Service Desk'])
  })
})
