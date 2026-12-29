import { beforeEach, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Editing a canned response sends the change and keeps what was not touched, its
// scope and place in the order included. Deleting one asks first.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/canned-responses' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { CannedResponsesPage } from './CannedResponsesPage'

let stored: Record<string, unknown>[]

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  stored = [{ id: 'cr-1', name: 'Greeting', body: 'Hello,', category_id: 'c-1', sort_order: 4 }]
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/canned-responses') return Promise.resolve({ data: [...stored] })
    if (url === '/admin/categories') return Promise.resolve({ data: [{ id: 'c-1', name: 'Hardware', sort_order: 1, active: true }] })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})

it('saves an edit and shows it', async () => {
  const patch = vi.spyOn(api, 'patch').mockImplementation(async (_url, body) => {
    stored = [{ ...stored[0], ...(body as object) }]
    return { data: stored[0] }
  })
  renderWithQuery(<CannedResponsesPage />)
  await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
  const name = screen.getByDisplayValue('Greeting')
  await userEvent.clear(name)
  await userEvent.type(name, 'Welcome')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))

  expect(await screen.findByRole('cell', { name: 'Welcome' })).toBeTruthy()
  expect(patch).toHaveBeenCalledTimes(1)
  const [url, body] = patch.mock.calls[0]
  expect(url).toBe('/admin/canned-responses/cr-1')
  expect(body).toMatchObject({ name: 'Welcome', body: 'Hello,', category_id: 'c-1', sort_order: 4 })
})

it('deletes only after the question is answered', async () => {
  const del = vi.spyOn(api, 'delete').mockImplementation(async () => {
    stored = []
    return { data: null }
  })
  renderWithQuery(<CannedResponsesPage />)
  await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
  const dialog = await screen.findByRole('dialog')
  expect(dialog.textContent).toContain('Greeting')
  expect(del).not.toHaveBeenCalled()

  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
  await waitFor(() => expect(screen.queryByText('Greeting')).toBeNull())
  expect(del.mock.calls.map(([url]) => url)).toEqual(['/admin/canned-responses/cr-1'])
})
