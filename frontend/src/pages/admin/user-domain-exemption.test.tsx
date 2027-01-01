import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// The allowed-domain list applies to every single sign-on, so an administrator
// can be exempted from it (PUT /admin/users/{id}/domain-exemption). The switch is
// on the user page of an administrator, and only there, and not on your own.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/users/u-2' } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: 'u-2' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { UserDetailPage } from './UserDetailPage'

const LABEL = 'Exempt from the allowed-domain list'

function mockApi(extra: Record<string, unknown> = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/users/u-2') {
      return Promise.resolve({
        data: {
          id: 'u-2', email: 'someone@example.com', display_name: 'Someone', role: 'admin', disabled: false,
          mfa_enabled: false, passkey_count: 0, has_password: true, auth_type: 'oidc', groups: [], domain_exempt: false,
          created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', ...extra,
        },
      })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

function signInAs(id: string) {
  useAuthStore.setState({
    user: {
      id, email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

beforeEach(() => {
  vi.restoreAllMocks()
  signInAs('u-1')
})

describe('Exempting an administrator from the allowed-domain list', () => {
  it('is offered for an administrator, and sends the new value after a confirmation', async () => {
    mockApi()
    const put = vi.spyOn(api, 'put').mockResolvedValue({ status: 204, data: undefined })
    renderWithQuery(<UserDetailPage />)

    const box = await screen.findByRole('checkbox', { name: LABEL })
    expect((box as HTMLInputElement).checked).toBe(false)
    await userEvent.click(box)
    expect(put).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByRole('button', { name: 'Exempt' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('/admin/users/u-2/domain-exemption', { exempt: true }))
    expect(put).toHaveBeenCalledTimes(1)
  })

  it('says what ending it costs, and sends false', async () => {
    mockApi({ domain_exempt: true })
    const put = vi.spyOn(api, 'put').mockResolvedValue({ status: 204, data: undefined })
    renderWithQuery(<UserDetailPage />)

    const box = await screen.findByRole('checkbox', { name: LABEL })
    expect((box as HTMLInputElement).checked).toBe(true)
    await userEvent.click(box)
    expect(await screen.findByText(/no longer sign in through single sign-on/i)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'End exemption' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('/admin/users/u-2/domain-exemption', { exempt: false }))
  })

  // The help text sends an administrator to the list, so it must name the
  // place the list is edited, and link to it.
  it('names the place the list is, and links to it', async () => {
    mockApi()
    renderWithQuery(<UserDetailPage />)
    await screen.findByRole('checkbox', { name: LABEL })
    const link = screen.getByRole('link', { name: 'Admin → System → Authentication → General → Allowed email domains' })
    expect(link.getAttribute('href')).toBe('/admin/settings/authentication')
    expect(screen.queryByText(/Settings → Authentication → Allowed domains/)).toBeNull()
  })

  it.each(['staff', 'user'])('is not offered for a %s account', async (role) => {
    mockApi({ role })
    renderWithQuery(<UserDetailPage />)
    await screen.findByText('Someone')
    expect(screen.queryByRole('checkbox', { name: LABEL })).toBeNull()
  })

  it('is not offered for a service account', async () => {
    mockApi({ role: 'staff', service_account: true, auth_type: 'service' })
    renderWithQuery(<UserDetailPage />)
    await screen.findByText('Someone')
    expect(screen.queryByRole('checkbox', { name: LABEL })).toBeNull()
  })

  it('is disabled on your own account, with the reason', async () => {
    signInAs('u-2')
    mockApi()
    renderWithQuery(<UserDetailPage />)
    const box = await screen.findByRole('checkbox', { name: LABEL })
    expect((box as HTMLInputElement).disabled).toBe(true)
    expect(screen.getByText('Another administrator must change this.')).toBeTruthy()
  })

  it('shows the warning the server answers with', async () => {
    mockApi({ domain_exempt: true })
    vi.spyOn(api, 'put').mockResolvedValue({
      status: 200, data: { warning: 'These administrators will no longer be able to sign in through single sign-on: someone@example.com.' },
    })
    renderWithQuery(<UserDetailPage />)

    await userEvent.click(await screen.findByRole('checkbox', { name: LABEL }))
    await userEvent.click(await screen.findByRole('button', { name: 'End exemption' }))

    expect(await screen.findByText(/someone@example.com\./)).toBeTruthy()
  })

  it('shows the server\'s reason when it is refused', async () => {
    mockApi({ domain_exempt: true })
    vi.spyOn(api, 'put').mockRejectedValue({
      isAxiosError: true,
      response: { status: 400, data: { error: { code: 'bad_request', message: 'this change would leave no administrator able to sign in' } } },
    })
    renderWithQuery(<UserDetailPage />)

    await userEvent.click(await screen.findByRole('checkbox', { name: LABEL }))
    await userEvent.click(await screen.findByRole('button', { name: 'End exemption' }))

    expect(await screen.findByText(/no administrator able to sign in/)).toBeTruthy()
  })
})
