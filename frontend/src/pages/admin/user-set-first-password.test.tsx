import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/u-2' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UserDetailPage } from './UserDetailPage'

// What the server holds: a password set by the page is there at the next read.
let account: { has_password: boolean; service_account: boolean; first_password_pending?: boolean }

beforeEach(() => {
  account = { has_password: false, service_account: false }
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/users/u-2') {
      return Promise.resolve({
        data: {
          id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'admin', disabled: false,
          mfa_enabled: false, auth_type: 'oidc', groups: [], ...account,
          created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
        },
      })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})
afterEach(() => vi.restoreAllMocks())

describe('an account with no password', () => {
  it('can be given one, and the page says what that means', async () => {
    renderWithQuery(<UserDetailPage />)
    expect(await screen.findByText('Set a password')).toBeTruthy()
    expect(screen.getByText(/this account has no password/i)).toBeTruthy()
    expect(screen.getByText(/the password you set is temporary/i)).toBeTruthy()
  })

  it('says an imported person has not chosen one yet, and how they can', async () => {
    account.first_password_pending = true
    renderWithQuery(<UserDetailPage />)
    expect(await screen.findByText(/has not chosen a password yet/i)).toBeTruthy()
    expect(screen.getByText(/they can with forgot password, or you can set one here/i)).toBeTruthy()
    expect(screen.queryByText(/second way to sign in/i)).toBeNull()
    expect(screen.getByPlaceholderText('New password')).toBeTruthy()
  })

  it('reads as an account with a password once it is set', async () => {
    const post = vi.spyOn(api, 'post').mockImplementation((() => {
      account.has_password = true
      return Promise.resolve({ data: undefined })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<UserDetailPage />)
    await userEvent.type(await screen.findByPlaceholderText('New password'), 'a-brand-new-password')
    await userEvent.click(screen.getByRole('button', { name: 'Set password' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith(
      '/admin/users/u-2/password', { new_password: 'a-brand-new-password', revoke_api_keys: false }))
    expect(await screen.findByText('Reset password')).toBeTruthy()
    expect(screen.queryByText(/this account has no password/i)).toBeNull()
  })

  it('is not given one by its own holder', async () => {
    useAuthStore.setState((s) => ({ user: s.user && { ...s.user, id: 'u-2' } }))
    renderWithQuery(<UserDetailPage />)
    expect(await screen.findByText(/change your own password on your account page/i)).toBeTruthy()
    expect(screen.queryByPlaceholderText('New password')).toBeNull()
  })

  it('is not offered one when it is a service account', async () => {
    account.service_account = true
    renderWithQuery(<UserDetailPage />)
    await screen.findAllByText('Someone')
    expect(screen.queryByPlaceholderText('New password')).toBeNull()
  })
})
