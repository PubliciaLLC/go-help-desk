import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, AxiosHeaders } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// FE-9, CTI-2, CTI-6, LINK-3: the Categories tree reorders from the keyboard,
// and a refused write says so instead of looking done.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/categories' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

// The real list is exercised in the browser; this one "drops" the last row first.
vi.mock('@/components/admin/SortableList', () => ({
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  SortableList: ({ items, onReorder, renderItem }: any) => (
    <>
      {items.length > 1 && (
        <button onClick={() => onReorder([items[items.length - 1].id, ...items.slice(0, -1).map((i: { id: string }) => i.id)])}>
          move last to first: {items[0].id[0]}
        </button>
      )}
      <ul>
        {/* eslint-disable-next-line @typescript-eslint/no-explicit-any */}
        {items.map((item: any) => (
          <li key={item.id}>{renderItem(item, <button aria-label={`Reorder ${item.label}`}>::</button>)}</li>
        ))}
      </ul>
    </>
  ),
}))

import { CategoriesPage } from './CategoriesPage'

const node = (id: string, name: string, sort_order: number) => ({ id, name, sort_order, active: true })
const CATS = [node('c-1', 'Hardware', 1), node('c-2', 'Network', 2)]
const TYPES = [node('t-1', 'Laptop', 1), node('t-2', 'Printer', 2)]
const ITEMS = [node('i-1', 'Battery', 1), node('i-2', 'Screen', 2)]

function refusal(status: number, message: string) {
  const headers = new AxiosHeaders()
  return new AxiosError('Request failed', 'ERR_BAD_REQUEST', { headers } as never, null, {
    status, statusText: 'x', headers, config: { headers } as never,
    data: { error: { code: 'conflict', message } },
  } as never)
}

function mockApi() {
  const get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/categories') return Promise.resolve({ data: CATS })
    if (url === '/admin/categories/c-1/types') return Promise.resolve({ data: TYPES })
    if (url === '/admin/categories/c-1/types/t-1/items') return Promise.resolve({ data: ITEMS })
    if (url === '/admin/groups') return Promise.resolve({ data: [{ id: 'g-1', name: 'Field staff', active: true }] })
    return Promise.resolve({ data: [] })
  }) as never)
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} } as never)
  const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} } as never)
  return { get, patch, post }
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

const rowOf = async (name: string) => (await screen.findByText(name)).closest('[data-archived]') as HTMLElement
const expand = async (name: string) =>
  userEvent.click(within(await rowOf(name)).getByRole('button', { name: 'Expand' }))

async function openTree() {
  renderWithQuery(<CategoriesPage />)
  await expand('Hardware')
  await expand('Laptop')
  await screen.findByText('Battery')
}

describe('reordering', () => {
  it.each([
    ['categories', 'c', '/admin/categories', ['c-2', 'c-1']],
    ['types', 't', '/admin/categories/c-1/types', ['t-2', 't-1']],
    ['items', 'i', '/admin/categories/c-1/types/t-1/items', ['i-2', 'i-1']],
  ])('writes one position per row for %s', async (_what, level, base, ids) => {
    const { patch } = mockApi()
    await openTree()
    await userEvent.click(screen.getByRole('button', { name: `move last to first: ${level}` }))
    await waitFor(() => expect(patch.mock.calls).toEqual(ids.map((id, i) => [`${base}/${id}`, { sort_order: i + 1 }])))
  })

  it('says a refused write was not saved, and reads the list again after every write has answered', async () => {
    const { get, patch } = mockApi()
    let finish!: () => void
    patch.mockImplementationOnce(() => Promise.reject(refusal(409, 'Not allowed.')))
    patch.mockImplementationOnce(() => new Promise((resolve) => { finish = () => resolve({ data: {} }) }) as never)
    renderWithQuery(<CategoriesPage />)
    await screen.findByText('Network')
    const reads = () => get.mock.calls.filter((c) => c[0] === '/admin/categories').length

    await userEvent.click(screen.getByRole('button', { name: 'move last to first: c' }))
    await new Promise((r) => setTimeout(r, 20))
    expect(reads()).toBe(1)
    finish()

    expect((await screen.findByRole('alert')).textContent).toBe('The new order was not saved. Not allowed.')
    await waitFor(() => expect(reads()).toBe(2))
  })
})

describe('a refused change', () => {
  it('keeps the rename open with what was typed, until it is cancelled', async () => {
    const { patch } = mockApi()
    patch.mockRejectedValue(refusal(409, 'That name is taken.'))
    renderWithQuery(<CategoriesPage />)
    await userEvent.click(within(await rowOf('Hardware')).getByRole('button', { name: 'Rename' }))
    const box = screen.getByDisplayValue('Hardware')
    await userEvent.clear(box)
    await userEvent.type(box, 'Network{Enter}')

    expect((await screen.findByRole('alert')).textContent).toBe('That name is taken.')
    expect(screen.getByDisplayValue('Network')).toBeTruthy()
    await userEvent.click(screen.getByTitle('Cancel'))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it.each([
    ['a type', 'Add type', 'Type name'],
    ['an item', 'Add item', 'Item name'],
  ])('says why %s was not added', async (_what, open, placeholder) => {
    const { post } = mockApi()
    post.mockRejectedValue(refusal(409, 'That name is taken.'))
    await openTree()
    await userEvent.click(screen.getByRole('button', { name: open }))
    await userEvent.type(screen.getByPlaceholderText(placeholder), 'Battery{Enter}')
    expect((await screen.findByRole('alert')).textContent).toBe('That name is taken.')
  })

  it('says why a group was not added', async () => {
    const { post } = mockApi()
    post.mockRejectedValue(refusal(409, 'That group is archived.'))
    renderWithQuery(<CategoriesPage />)
    await expand('Hardware')
    await userEvent.click(await screen.findByRole('button', { name: 'Add group' }))
    await userEvent.selectOptions(await screen.findByRole('combobox'), await screen.findByRole('option', { name: 'Field staff' }))
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect((await screen.findByRole('alert')).textContent).toBe('That group is archived.')
  })
})

describe('the delete dialogs', () => {
  it.each([
    ['Battery', 'Delete item', 'This cannot be undone. It is refused while any ticket uses the item; archive it instead.'],
    ['Laptop', 'Delete type', 'All items under this type are deleted too. This cannot be undone. It is refused while any ticket uses the type; archive it instead.'],
    ['Hardware', 'Delete category', 'All types and items under this category are deleted too. This cannot be undone. It is refused while any ticket uses the category; archive it instead.'],
  ])('for %s says deleting is refused while tickets use it', async (name, title, text) => {
    mockApi()
    await openTree()
    await userEvent.click(within(await rowOf(name)).getByRole('button', { name: title }))
    expect(within(await screen.findByRole('dialog')).getByText(text)).toBeTruthy()
  })
})

describe('a list that could not be read', () => {
  it.each(['/admin/categories', '/admin/categories/c-1/types', '/admin/categories/c-1/types/t-1/items'])(
    'says so: %s', async (failing) => {
      const { get } = mockApi()
      const working = get.getMockImplementation()!
      get.mockImplementation(((url: string) =>
        url === failing ? Promise.reject(refusal(500, 'Database is down.')) : working(url)) as never)
      renderWithQuery(<CategoriesPage />)
      if (failing !== '/admin/categories') await expand('Hardware')
      if (failing.endsWith('items')) await expand('Laptop')
      expect((await screen.findByRole('alert')).textContent).toContain('Database is down.')
    })
})
