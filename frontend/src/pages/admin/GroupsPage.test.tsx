import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/groups' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { GroupsPage } from './GroupsPage'

const person = (id: string, name: string, role: string) => ({
  id, email: `${id}@example.com`, display_name: name, role, disabled: false,
  created_at: '2026-01-01T00:00:00Z',
})

// Two staff on page 1 and a third on page 2, of three; one administrator.
const STAFF_P1 = [person('s1', 'Sam One', 'staff'), person('s2', 'Sue Two', 'staff')]
const STAFF_P2 = [person('s3', 'Stu Three', 'staff')]
const ADMINS = [person('a1', 'Ada Admin', 'admin')]

let usersCalls: Array<Record<string, unknown>> = []

beforeEach(() => {
  vi.restoreAllMocks()
  usersCalls = []
  useAuthStore.setState({
    user: {
      id: 'admin-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string, cfg?: { params?: Record<string, unknown> }) => {
    if (url === '/admin/groups') return Promise.resolve({ data: [{ id: 'g1', name: 'Tier 1', description: '' }] })
    if (url === '/admin/groups/g1/members') return Promise.resolve({ data: [] })
    if (url === '/admin/users') {
      const params = cfg?.params ?? {}
      usersCalls.push(params)
      if (params.role === 'admin') return Promise.resolve({ data: ADMINS, headers: { 'x-total-count': '1' } })
      return Promise.resolve({
        data: params.page === 1 ? STAFF_P1 : params.page === 2 ? STAFF_P2 : [],
        headers: { 'x-total-count': '3' },
      })
    }
    return Promise.resolve({ data: [] })
  }) as never)
})

describe('GroupsPage add-member picker', () => {
  // GET /admin/users is page 1 of 50 without a page (C-14): a picker that read
  // only that would drop every account past the first page, silently.
  it('offers every staff member and administrator, not only the first page', async () => {
    renderWithQuery(<GroupsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /Members/ }))

    await waitFor(() => expect(screen.getByRole('option', { name: /Stu Three/ })).toBeTruthy())
    expect(screen.getByRole('option', { name: /Sam One/ })).toBeTruthy()
    expect(screen.getByRole('option', { name: /Ada Admin/ })).toBeTruthy()
    // Always paged, and always for the roles that can be members.
    expect(usersCalls.length).toBeGreaterThan(0)
    for (const p of usersCalls) {
      expect(p.page).toBeTypeOf('number')
      expect(['staff', 'admin']).toContain(p.role)
    }
    expect(usersCalls.some((p) => p.page === 2)).toBe(true)
  })
})
