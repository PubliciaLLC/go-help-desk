import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// An account bound to one single sign-on provider that signs in through the
// other is refused (account_link_refused). The administrator's way out is to
// clear the binding: DELETE /admin/users/{id}/sso-binding. The button is on the
// user page of an account that has one, and only there.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/u-2' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UserDetailPage } from './UserDetailPage'

function mockApi(authType: string, extra: Record<string, unknown> = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/users/u-2') {
      return Promise.resolve({
        data: {
          id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'staff', disabled: false,
          mfa_enabled: false, passkey_count: 0, has_password: authType.includes('local'), auth_type: authType, groups: [],
          created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', ...extra,
        },
      })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

describe('Clearing a single sign-on binding on the admin user page', () => {
  it('clears it after a confirmation that says what happens next', async () => {
    mockApi('oidc')
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined })
    renderWithQuery(<UserDetailPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Clear binding' }))
    expect(del).not.toHaveBeenCalled()
    // What it costs, and what it does not: nothing is signed out, and the next
    // sign-in links the account again.
    expect(await screen.findByText(/linked to that sign-in again/i)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }))

    await waitFor(() => expect(del).toHaveBeenCalledWith('/admin/users/u-2/sso-binding', { _localProof: true }))
    expect(del).toHaveBeenCalledTimes(1)
  })

  it.each(['saml', 'oidc', 'saml+oidc', 'local+saml', 'both', 'local+oidc'])(
    'is offered for an account whose sign-in is %s',
    async (authType) => {
      mockApi(authType)
      renderWithQuery(<UserDetailPage />)
      expect(await screen.findByRole('button', { name: 'Clear binding' })).toBeTruthy()
    },
  )

  it.each(['local', 'service'])('is not offered for an account whose sign-in is %s', async (authType) => {
    mockApi(authType, authType === 'service' ? { service_account: true } : {})
    renderWithQuery(<UserDetailPage />)
    await screen.findByText('Someone')
    expect(screen.queryByRole('button', { name: 'Clear binding' })).toBeNull()
  })

  it('shows the server\'s reason when it is refused', async () => {
    mockApi('oidc', { role: 'admin' })
    vi.spyOn(api, 'delete').mockRejectedValue({
      isAxiosError: true,
      response: { status: 400, data: { error: { code: 'bad_request', message: 'this administrator has no password, so the binding is their only way in' } } },
    })
    renderWithQuery(<UserDetailPage />)

    await userEvent.click(await screen.findByRole('button', { name: 'Clear binding' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Clear' }))

    expect(await screen.findByText(/their only way in/)).toBeTruthy()
  })

  // The server never links an administrator by address, so the page must not
  // promise one that their next single sign-on links the account again.
  it.each([
    ['admin', true],
    ['staff', false],
    ['user', false],
  ])('says what the next sign-in does for the role %s', async (role, isAdmin) => {
    mockApi('local+oidc', { role })
    renderWithQuery(<UserDetailPage />)

    const relinks = /next sign-in link it again|linked to that sign-in again/i
    const password = /sign in with their password.*not linked to an administrator by email address/i
    const expectText = (scope: HTMLElement) => {
      expect(within(scope).queryAllByText(relinks)).toHaveLength(isAdmin ? 0 : 1)
      expect(within(scope).queryAllByText(password)).toHaveLength(isAdmin ? 1 : 0)
    }

    const button = await screen.findByRole('button', { name: 'Clear binding' })
    expectText(document.body)
    await userEvent.click(button)
    expectText(await screen.findByRole('dialog'))
  })
})
