import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// S-4: the "Add group" picker on a category offers active groups only. A group
// already in scope that is archived stays listed, labelled "(archived)".

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/categories' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { CategoriesPage } from './CategoriesPage'

const CAT = { id: 'c-1', name: 'Hardware', sort_order: 1, active: true }
const ALL_GROUPS = [
  { id: 'g-1', name: 'Service Desk', description: '', active: true },
  { id: 'g-3', name: 'Tier 2', description: '', active: false },
]

function mockApi(inScope: object[]) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/categories') return Promise.resolve({ data: [CAT] })
    if (url === '/admin/categories/c-1/types') return Promise.resolve({ data: [] })
    if (url === '/admin/categories/c-1/groups') return Promise.resolve({ data: inScope })
    if (url === '/admin/groups') return Promise.resolve({ data: ALL_GROUPS })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

async function openAddGroup() {
  const row = (await screen.findByText('Hardware')).closest('[data-archived]') as HTMLElement
  await userEvent.click(within(row).getByRole('button', { name: 'Expand' }))
  await userEvent.click(await screen.findByRole('button', { name: /add group/i }))
  return screen.findByRole('option', { name: 'Service Desk' })
}

describe('the add-group picker on a category', () => {
  it('offers active groups only', async () => {
    mockApi([])
    renderWithQuery(<CategoriesPage />)
    await openAddGroup()
    const picker = screen.getByRole('option', { name: 'Service Desk' }).closest('select') as HTMLSelectElement
    expect(within(picker).getAllByRole('option').map((o) => o.textContent)).toEqual(['Select group…', 'Service Desk'])
  })

  it('labels an archived group already in scope', async () => {
    mockApi([ALL_GROUPS[1]])
    renderWithQuery(<CategoriesPage />)
    await openAddGroup()
    expect(await screen.findByText('Tier 2 (archived)')).toBeTruthy()
  })
})
