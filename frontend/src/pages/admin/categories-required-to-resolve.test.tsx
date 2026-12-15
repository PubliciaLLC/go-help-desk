import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Required to resolve (#603, B3) on the other side of the same rows: the
// Categories page writes the place the Custom Fields page does.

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

function assignment(required: boolean) {
  return {
    id: 'a-1', field_def_id: 'f-1', scope_type: 'category', scope_id: 'c-1', sort_order: 1,
    visible_on_new: true, required_on_new: false, visible_to_guests: false, required_to_resolve: required,
    field_def: { id: 'f-1', name: 'Region', field_type: 'text', sort_order: 1, active: true, created_at: '' },
  }
}

function mockApi(required: boolean) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/categories') return Promise.resolve({ data: [{ id: 'c-1', name: 'Hardware', sort_order: 1, active: true }] })
    if (url === '/admin/categories/c-1/fields') return Promise.resolve({ data: [assignment(required)] })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  return vi.spyOn(api, 'patch').mockResolvedValue({ data: {} } as never)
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

describe('Categories page: Required to resolve', () => {
  it('is a checkbox on each field, named for the field, ticked where it is on', async () => {
    mockApi(true)
    renderWithQuery(<CategoriesPage />)
    await openCategory()
    const box = (await screen.findByRole('checkbox', { name: 'Required to resolve for Region' })) as HTMLInputElement
    expect(box.checked).toBe(true)
    expect(box.disabled).toBe(false)
  })

  it('patches the assignment when it is toggled', async () => {
    const patch = mockApi(false)
    renderWithQuery(<CategoriesPage />)
    await openCategory()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Required to resolve for Region' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/categories/c-1/fields/a-1', { required_to_resolve: true }))
  })
})
