import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// S-4: the catch-all group picker offers active groups only. A catch-all that
// is already an archived group is shown, labelled, so the saved value is not
// blank; nobody newly picks one.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/routing' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { RoutingPage } from './RoutingPage'

const GROUPS = [
  { id: 'g-1', name: 'Service Desk', description: '', active: true },
  { id: 'g-2', name: 'Networking', description: '', active: true },
  { id: 'g-3', name: 'Tier 2', description: '', active: false },
]

function mockApi(settings: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/groups') return Promise.resolve({ data: GROUPS })
    if (url === '/staff') return Promise.resolve({ data: [] })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-admin', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

describe('the routing catch-all picker and archived groups', () => {
  it('offers active groups only when the catch-all is not archived', async () => {
    mockApi({})
    renderWithQuery(<RoutingPage />)

    const picker = await screen.findByRole('combobox', { name: 'Catch-all group' })
    const options = within(picker).getAllByRole('option').map((o) => o.textContent)
    expect(options).toEqual(['None', 'Service Desk', 'Networking'])
  })

  it('names an archived catch-all, so the saved value is shown', async () => {
    mockApi({ auto_assign_group_id: 'g-3' })
    renderWithQuery(<RoutingPage />)

    const picker = (await screen.findByRole('combobox', { name: 'Catch-all group' })) as HTMLSelectElement
    expect(within(picker).getByRole('option', { name: 'Tier 2 (archived)' })).toBeTruthy()
    await vi.waitFor(() => expect(picker.value).toBe('g-3'))
  })
})
