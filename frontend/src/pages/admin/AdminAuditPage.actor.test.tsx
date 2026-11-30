import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/audit' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { AdminAuditPage } from './AdminAuditPage'

// The Actor filter names an audit entry's actor, and an actor can be anybody: a
// requester who replied, a colleague, a service account. The staff list names
// staff only (and, since 1.3.0, no requester), so the filter searches the
// accounts through GET /admin/users, which this page's administrators may read.

afterEach(() => {
  vi.useRealTimers()
})

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'admin-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

const account = (id: string, display_name: string, email: string, role = 'user') => ({
  id, display_name, email, role, mfa_enabled: false, disabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
})

function mockApi() {
  return vi.spyOn(api, 'get').mockImplementation(((url: string, cfg?: { params?: Record<string, unknown> }) => {
    if (url === '/admin/audit') {
      return Promise.resolve({ data: { entries: [], total: 0, total_capped: false, has_more: false, details_searched: false } })
    }
    if (url === '/admin/users') {
      const q = String(cfg?.params?.q ?? '').toLowerCase()
      const all = [
        account('u-req', 'Rita Requester', 'rita@example.com'),
        account('u-sam', 'Sam Staff', 'sam@example.com', 'staff'),
      ]
      const data = all.filter((u) => u.display_name.toLowerCase().includes(q) || u.email.includes(q))
      return Promise.resolve({ data, headers: { 'x-total-count': String(data.length) } })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

const auditParams = (get: ReturnType<typeof mockApi>) =>
  get.mock.calls
    .filter((c) => c[0] === '/admin/audit')
    .map((c) => (c[1] as { params?: Record<string, unknown> } | undefined)?.params ?? {})

describe('AdminAuditPage, the Actor filter', () => {
  it('finds a requester through the user search and filters by their id', async () => {
    const get = mockApi()
    renderWithQuery(<AdminAuditPage />)

    await userEvent.type(await screen.findByLabelText(/^actor$/i), 'rita')
    await userEvent.click(await screen.findByRole('button', { name: /rita requester/i }))

    await waitFor(() => expect(auditParams(get).some((p) => p.actor_id === 'u-req')).toBe(true))
    // The search went to the administrator's user list, paged, with the text. The
    // LAST lookup is the one that found her: on a slow machine the debounce can
    // fire between keystrokes and send a shorter text first.
    const lookups = get.mock.calls.filter((c) => c[0] === '/admin/users')
    expect((lookups[lookups.length - 1][1] as { params: Record<string, unknown> }).params).toMatchObject({ page: 1, q: 'rita' })
  })

  it('never reads the staff list', async () => {
    const get = mockApi()
    renderWithQuery(<AdminAuditPage />)
    await screen.findByLabelText(/^actor$/i)
    await userEvent.type(screen.getByLabelText(/^actor$/i), 'sam')
    await screen.findByRole('button', { name: /sam staff/i })
    expect(get.mock.calls.map((c) => c[0])).not.toContain('/staff')
  })

  it('shows who is selected and clears the filter', async () => {
    const get = mockApi()
    renderWithQuery(<AdminAuditPage />)

    await userEvent.type(await screen.findByLabelText(/^actor$/i), 'sam')
    await userEvent.click(await screen.findByRole('button', { name: /sam staff/i }))
    expect(await screen.findByText('Sam Staff')).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: /clear actor/i }))
    await waitFor(() => {
      const calls = auditParams(get)
      expect(calls[calls.length - 1].actor_id).toBeUndefined()
    })
  })

  it('does not search for a single character', async () => {
    const get = mockApi()
    renderWithQuery(<AdminAuditPage />)
    const box = await screen.findByLabelText(/^actor$/i)
    // Fake time, so "the debounce has had its chance" is a fact and not a sleep.
    vi.useFakeTimers()
    // fireEvent, not userEvent: Testing Library only knows jest's fake timers, and
    // userEvent's own wait would never return under vitest's.
    fireEvent.change(box, { target: { value: 's' } })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000)
    })
    expect(get.mock.calls.map((c) => c[0])).not.toContain('/admin/users')
  })
})
