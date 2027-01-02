import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// 1.3.0 (C-03): disabling an account deletes every API key it owns, and pauses
// the webhooks those keys made. The confirmation says so, with the count.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/u-2' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UserDetailPage } from './UserDetailPage'

const USER = {
  id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'staff', disabled: false,
  mfa_enabled: false, has_password: true, auth_type: 'local', groups: [],
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}
const key = (id: string, owner: string) => ({ id, name: id, user_id: owner, scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z' })

let keys: unknown
let user: Record<string, unknown>

beforeEach(() => {
  keys = [key('k-1', 'u-2'), key('k-2', 'u-2'), key('k-3', 'u-9')]
  user = USER
  useAuthStore.setState({
    user: { id: 'u-1', email: 'a@example.com', display_name: 'Admin', role: 'admin', mfa_enabled: true, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/users/u-2') return Promise.resolve({ data: user })
    if (url === '/admin/api-keys') return keys instanceof Error ? Promise.reject(keys) : Promise.resolve({ data: keys })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})
afterEach(() => vi.restoreAllMocks())

async function clickDisable() {
  renderWithQuery(<UserDetailPage />)
  await userEvent.click(await screen.findByRole('button', { name: 'Disable' }))
  return screen.findByRole('dialog')
}

describe('disabling an account', () => {
  it('asks first, and names how many keys go', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    const dialog = await clickDisable()
    expect(await within(dialog).findByText(
      'This also deletes their 2 API keys; webhooks they set up with those keys stop until an administrator re-approves them.',
    )).toBeTruthy()
    expect(patch).not.toHaveBeenCalled()
  })

  it('counts only that account\'s keys, and says "key" for one', async () => {
    keys = [key('k-1', 'u-2'), key('k-3', 'u-9')]
    const dialog = await clickDisable()
    expect(await within(dialog).findByText(/This also deletes their 1 API key;/)).toBeTruthy()
  })

  it('says nothing about keys when there are none', async () => {
    keys = [key('k-3', 'u-9')]
    const dialog = await clickDisable()
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Disable' }).hasAttribute('disabled')).toBe(false))
    expect(within(dialog).queryByText(/API key/)).toBeNull()
    expect(within(dialog).getByText(/can no longer sign in/i)).toBeTruthy()
  })

  it('still asks when the key list cannot be read, without claiming a number', async () => {
    keys = new Error('boom')
    const dialog = await clickDisable()
    expect(await within(dialog).findByText(/This also deletes any API keys they hold;/)).toBeTruthy()
  })

  it('confirming disables', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    const dialog = await clickDisable()
    await within(dialog).findByText(/2 API keys/)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disable' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/users/u-2', { disabled: true }))
  })

  it('cancelling does not', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    const dialog = await clickDisable()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(patch).not.toHaveBeenCalled()
  })

  it('enabling needs no question', async () => {
    user = { ...USER, disabled: true }
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    renderWithQuery(<UserDetailPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Enable' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/users/u-2', { disabled: false }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
