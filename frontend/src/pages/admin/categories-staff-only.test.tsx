import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// A staff-only field is never offered to guests (#603, B1), so the Categories
// page's Offer to guests box is off for it, with the reason beside it.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/categories' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, children, ...rest }: any) => (
    <a href={search ? `${to}?${new URLSearchParams(search).toString()}` : to} {...rest}>
      {children}
    </a>
  ),
}))

import { CategoriesPage } from './CategoriesPage'

function assignment(staffOnly: boolean) {
  return {
    id: 'a-1', field_def_id: 'f-1', scope_type: 'category', scope_id: 'c-1', sort_order: 1,
    visible_on_new: true, required_on_new: false, visible_to_guests: false,
    field_def: { id: 'f-1', name: 'Region', field_type: 'text', sort_order: 1, active: true, created_at: '', ...(staffOnly ? { staff_only: true } : {}) },
  }
}

function mockApi(staffOnly: boolean) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/categories') return Promise.resolve({ data: [{ id: 'c-1', name: 'Hardware', sort_order: 1, active: true }] })
    if (url === '/admin/categories/c-1/fields') return Promise.resolve({ data: [assignment(staffOnly)] })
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

async function openCategory() {
  const row = (await screen.findByText('Hardware')).closest('[data-archived]') as HTMLElement
  await userEvent.click(within(row).getByRole('button', { name: 'Expand' }))
}

describe('Categories page: a staff-only field', () => {
  it('cannot be offered to guests, and says why', async () => {
    mockApi(true)
    renderWithQuery(<CategoriesPage />)
    await openCategory()

    const box = (await screen.findByRole('checkbox', { name: 'Offer to guests for Region' })) as HTMLInputElement
    expect(box.disabled).toBe(true)
    expect(screen.getByText('Staff only: never offered to guests.')).toBeTruthy()
  })

  it('leaves the box alone for any other field', async () => {
    mockApi(false)
    renderWithQuery(<CategoriesPage />)
    await openCategory()

    const box = (await screen.findByRole('checkbox', { name: 'Offer to guests for Region' })) as HTMLInputElement
    expect(box.disabled).toBe(false)
    expect(screen.queryByText(/never offered to guests/)).toBeNull()
  })
})
