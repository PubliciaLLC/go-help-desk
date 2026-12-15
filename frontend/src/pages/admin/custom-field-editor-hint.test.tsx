import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// What an administrator is told where they decide whether a field is on the
// new-ticket form (1.3.0, H3; DESIGN, "Custom fields: who sees what"): the form
// is not a way to hide a field's value from the requester, because a requester
// reads every value their ticket holds. What does hide a field is Staff only
// (#603), and the hint says so.
const HINT =
  'Not showing a field on the form does not hide it: a value staff enter is shown to the requester on their ticket. To keep a field from requesters, set Who sees it to Staff only.'

let search: { field?: string } = {}

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/categories' } }),
  useSearch: () => search,
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children }: any) => <a href={to}>{children}</a>,
}))

import { CategoriesPage } from './CategoriesPage'
import { CustomFieldsPage } from './CustomFieldsPage'

const D = '2026-01-01T00:00:00Z'

beforeEach(() => {
  vi.restoreAllMocks()
  search = {}
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: D, updated_at: D,
    },
  })
})

describe('the field editor, under Show on new-ticket form', () => {
  it('Categories: says a field kept off the form is still shown to the requester', async () => {
    vi.spyOn(api, 'get').mockImplementation((async (url: string) => {
      if (url === '/admin/categories') return { data: [{ id: 'c-1', name: 'Hardware', sort_order: 1, active: true }] }
      if (url === '/admin/categories/c-1/fields') {
        return {
          data: [{
            id: 'a-1', field_def_id: 'f-1', scope_type: 'category', scope_id: 'c-1', sort_order: 1,
            visible_on_new: false, required_on_new: false,
            field_def: { id: 'f-1', name: 'Region', field_type: 'text', sort_order: 1, active: true, created_at: D },
          }],
        }
      }
      return { data: [] }
    }) as never)
    renderWithQuery(<CategoriesPage />)
    const row = (await screen.findByText('Hardware')).closest('[data-archived]') as HTMLElement
    await userEvent.click(within(row).getByRole('button', { name: 'Expand' }))

    const box = await screen.findByRole('checkbox', { name: 'Show on new-ticket form for Region' })
    const hint = screen.getByText(HINT)
    // Described by it, so a screen reader reads it with the checkbox.
    expect(box.getAttribute('aria-describedby')).toBe(hint.id)
  })

  it('Custom Fields: says it where the places are', async () => {
    vi.spyOn(api, 'get').mockImplementation((async (url: string) => {
      const m = url.match(/^\/admin\/custom-fields\/([^/]+)\/(assignments|usage)$/)
      if (url === '/admin/custom-fields') {
        return { data: [{ id: 'f-1', name: 'Region', field_type: 'text', sort_order: 1, active: true, created_at: D, place_count: 1 }] }
      }
      if (m && m[2] === 'assignments') {
        return {
          data: [{
            id: 'a-1', field_def_id: 'f-1', scope_type: 'category', scope_id: 'c-1', sort_order: 0,
            visible_on_new: false, required_on_new: false, category: { id: 'c-1', name: 'Hardware', active: true }, type: null, item: null,
          }],
        }
      }
      if (m && m[2] === 'usage') return { data: { tickets_with_value: 0, values: [] } }
      return { data: [] }
    }) as never)
    renderWithQuery(<CustomFieldsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /^Region/ }))

    const box = await screen.findByRole('checkbox', { name: 'Show on new-ticket form at Hardware' })
    const hint = screen.getByText(HINT)
    expect(box.getAttribute('aria-describedby')).toBe(hint.id)
  })
})
