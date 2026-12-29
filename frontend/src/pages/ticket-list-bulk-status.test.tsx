import { beforeEach, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Changing the status of several tickets at once. The requests go out together,
// so one refusal does not undo the others: the page counts them, gives the
// server's reason, and keeps only the refused tickets selected.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
  useRouterState: () => ({ location: { pathname: '/tickets' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, params, children, ...rest }: any) => (
    <a href={params ? String(to).replace('$id', params.id) : to} {...rest}>{children}</a>
  ),
}))

import { TicketListPage } from './TicketListPage'

const STATUSES = ['New', 'Pending'].map((name, i) =>
  ({ id: `st-${name.toLowerCase()}`, name, kind: 'system', sort_order: i, color: '#888', active: true, ticket_count: 1 }))
const TICKETS = [1, 2, 3].map((n) => ({
  id: `tk-${n}`, tracking_number: `GHD-2026-00000${n}`, subject: `Ticket ${n}`, description: '', category_id: 'cat-1',
  priority: 'medium', status_id: 'st-new', created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z',
}))

const box = (n: number) => screen.getByRole('checkbox', { name: `Select ticket GHD-2026-00000${n}` }) as HTMLInputElement

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam Staff', role: 'staff', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  const data: Record<string, unknown> = { '/tickets': TICKETS, '/statuses': STATUSES, '/site': {} }
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(api, 'get').mockImplementation(((url: string) => Promise.resolve({ data: data[url] ?? [] })) as any)
})

async function applyPendingTo(...picked: number[]) {
  renderWithQuery(<TicketListPage />)
  await screen.findByRole('checkbox', { name: 'Select ticket GHD-2026-000001' })
  for (const n of picked) await userEvent.click(box(n))
  const apply = screen.getByRole('button', { name: 'Apply' })
  await userEvent.selectOptions(apply.parentElement!.querySelector('select')!, 'st-pending')
  await userEvent.click(apply)
}

it('sends one change for each selected ticket and clears the selection', async () => {
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
  await applyPendingTo(1, 3)

  await waitFor(() => expect(screen.queryByRole('button', { name: 'Apply' })).toBeNull())
  expect(patch.mock.calls).toEqual([
    ['/tickets/tk-1', { status_id: 'st-pending' }],
    ['/tickets/tk-3', { status_id: 'st-pending' }],
  ])
  expect(box(1).checked).toBe(false)
})

it('counts a refusal, gives its reason and keeps that ticket selected', async () => {
  vi.spyOn(api, 'patch').mockImplementation((url: string) =>
    url === '/tickets/tk-2'
      ? Promise.reject(new AxiosError('refused', undefined, undefined, undefined, {
          status: 422, data: { error: { code: 'refused', message: 'Fill in Asset tag first' } },
          // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } as any))
      : Promise.resolve({ data: {} }))
  await applyPendingTo(1, 2, 3)

  expect((await screen.findByText(/refused/)).textContent).toBe('2 of 3 updated. 1 refused: Fill in Asset tag first')
  expect([1, 2, 3].map((n) => box(n).checked)).toEqual([false, true, false])
})
