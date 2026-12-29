import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Linking a group to a category or a type, and removing the link. This page is
// the only place to do it, and routing and staff visibility depend on it.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/categories' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { CategoriesPage } from './CategoriesPage'

const DESK = { id: 'g-1', name: 'Service Desk', description: '', active: true }
const CATEGORY_GROUPS = '/admin/categories/c-1/groups'
const TYPE_GROUPS = '/admin/categories/c-1/types/t-1/groups'

// The links the fake server holds, by the address that lists them.
let linked: Record<string, object[]>

beforeEach(() => {
  vi.restoreAllMocks()
  linked = { [CATEGORY_GROUPS]: [], [TYPE_GROUPS]: [] }
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/categories') return Promise.resolve({ data: [{ id: 'c-1', name: 'Hardware', sort_order: 1, active: true }] })
    if (url === '/admin/categories/c-1/types') return Promise.resolve({ data: [{ id: 't-1', category_id: 'c-1', name: 'Laptop', sort_order: 1, active: true }] })
    if (url === '/admin/groups') return Promise.resolve({ data: [DESK] })
    return Promise.resolve({ data: linked[url] ?? [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})

/** The part of the tree that belongs to one row, its opened panel included. */
async function openRow(name: string): Promise<HTMLElement> {
  const row = (await screen.findByText(name)).closest('[data-archived]') as HTMLElement
  await userEvent.click(within(row).getByRole('button', { name: 'Expand' }))
  return row.parentElement as HTMLElement
}

describe.each([
  { level: 'category', address: CATEGORY_GROUPS, scope: { category_id: 'c-1' }, open: () => openRow('Hardware') },
  {
    level: 'type',
    address: TYPE_GROUPS,
    scope: { category_id: 'c-1', type_id: 't-1' },
    open: async () => {
      await openRow('Hardware')
      return openRow('Laptop')
    },
  },
])('the groups of a $level', ({ address, scope, open }) => {
  it('adds a link and shows it', async () => {
    const post = vi.spyOn(api, 'post').mockImplementation(async () => {
      linked[address] = [DESK]
      return { data: null }
    })
    renderWithQuery(<CategoriesPage />)
    const panel = within(await open())

    await userEvent.click(await panel.findByRole('button', { name: 'Add group' }))
    await panel.findByRole('option', { name: 'Service Desk' })
    await userEvent.selectOptions(panel.getByRole('combobox'), 'g-1')
    await userEvent.click(panel.getByRole('button', { name: 'Add' }))

    expect(await panel.findByRole('button', { name: 'Remove group' })).toBeTruthy()
    expect(panel.getByText('Service Desk')).toBeTruthy()
    expect(post).toHaveBeenCalledTimes(1)
    const [url, body] = post.mock.calls[0]
    expect(url).toBe('/admin/groups/g-1/scopes')
    // Compared as sent: a category link carries no type_id.
    expect(JSON.parse(JSON.stringify(body))).toEqual(scope)
  })

  it('removes a link', async () => {
    linked[address] = [DESK]
    const del = vi.spyOn(api, 'delete').mockImplementation(async () => {
      linked[address] = []
      return { data: null }
    })
    renderWithQuery(<CategoriesPage />)
    const panel = within(await open())

    await userEvent.click(await panel.findByRole('button', { name: 'Remove group' }))

    await waitFor(() => expect(panel.queryByText('Service Desk')).toBeNull())
    expect(del).toHaveBeenCalledTimes(1)
    const [url, config] = del.mock.calls[0]
    expect(url).toBe('/admin/groups/g-1/scopes')
    expect(JSON.parse(JSON.stringify(config?.data))).toEqual(scope)
  })
})
