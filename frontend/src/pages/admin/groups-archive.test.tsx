import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, AxiosHeaders } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// S-4 (1.3.0): a group is archived, not deleted, once a ticket holds it. Archiving
// asks first; restoring does not. A refused delete (409 group_in_use) offers to
// archive instead.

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

function refusal(status: number, code: string, message: string) {
  const headers = new AxiosHeaders()
  return new AxiosError('Request failed', 'ERR_BAD_REQUEST', { headers } as never, null, {
    status,
    statusText: 'x',
    headers,
    config: { headers } as never,
    data: { error: { code, message } },
  } as never)
}

function mockApi(group: object = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/groups') return Promise.resolve({ data: [{ id: 'g1', name: 'Tier 1', description: '', active: true, ...group }] })
    if (url === '/admin/groups/g1/members') return Promise.resolve({ data: [] })
    return Promise.resolve({ data: [], headers: { 'x-total-count': '0' } })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} } as any)
  return { patch }
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'admin-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

// The dialog's confirm button is rendered last, after the row's own buttons.
function dialogButton(name: string) {
  const all = screen.getAllByRole('button', { name })
  return all[all.length - 1]
}

describe('archiving a group', () => {
  it('asks first, then sends active false', async () => {
    const { patch } = mockApi()
    renderWithQuery(<GroupsPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Archive group' }))
    expect(await screen.findByText('Archive group "Tier 1"?')).toBeTruthy()
    expect(patch).not.toHaveBeenCalled()

    await userEvent.click(dialogButton('Archive group'))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/groups/g1', { active: false }))
  })

  it('sends nothing when cancelled', async () => {
    const { patch } = mockApi()
    renderWithQuery(<GroupsPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Archive group' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(patch).not.toHaveBeenCalled()
  })

  it('greys an archived group, labels it, and restores it without a dialog', async () => {
    const { patch } = mockApi({ active: false })
    renderWithQuery(<GroupsPage />)

    const name = await screen.findByText('Tier 1')
    expect(name.closest('[data-archived]')?.getAttribute('data-archived')).toBe('true')
    expect(screen.getByText('Archived')).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: 'Restore group' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/groups/g1', { active: true }))
    expect(screen.queryByText('Archive group "Tier 1"?')).toBeNull()
  })
})

describe('deleting a group', () => {
  it('a group a ticket holds is refused, and the dialog offers to archive it instead', async () => {
    mockApi()
    const del = vi.spyOn(api, 'delete').mockRejectedValue(
      refusal(409, 'group_in_use', 'group in use: it is used by 2 ticket(s); archive it instead'),
    )
    renderWithQuery(<GroupsPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Delete group' }))
    await userEvent.click(dialogButton('Delete group'))

    expect(del).toHaveBeenCalledWith('/admin/groups/g1')
    expect(await screen.findByText(/it is used by 2 ticket/)).toBeTruthy()
    await userEvent.click(dialogButton('Archive instead'))
    expect(await screen.findByText('Archive group "Tier 1"?')).toBeTruthy()
  })
})
