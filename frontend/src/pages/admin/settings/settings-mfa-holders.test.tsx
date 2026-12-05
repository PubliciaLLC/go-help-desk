import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// S1, the Authentication page's count (section 6.2, commit 1): how many people
// hold a second step, and what turning the setting off would do to them. The
// count is information about the setting; the warning shows only while the
// setting is drafted off and somebody holds a factor.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { AuthenticationSettingsPage } from './AuthenticationSettingsPage'

const WARNING_MANY = 'people have set up an authenticator app or a passkey. While this is off they are not asked for it when they sign in.'
const WARNING_ONE = 'person has set up an authenticator app or a passkey. While this is off they are not asked for it when they sign in.'

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => vi.restoreAllMocks())

async function renderAuthentication(settings: Record<string, unknown>, holders: Record<string, number> | undefined) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/post-upgrade') {
      return Promise.resolve({ data: { old_password_accounts: 0, factor_holders: holders } })
    }
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  renderWithQuery(<AuthenticationSettingsPage />)
  await screen.findByRole('heading', { name: 'Authentication' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
}

describe('the second-step count on the Authentication page', () => {
  it('with the setting off and three holders, warns and gives the split by role', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 1, staff: 1, user: 1 })
    expect(await screen.findByText(`3 ${WARNING_MANY}`)).toBeTruthy()
    expect(screen.getByText('Administrators 1, staff 1, requesters 1')).toBeTruthy()
  })

  it('a single holder is said in the singular', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 1 })
    expect(await screen.findByText(`1 ${WARNING_ONE}`)).toBeTruthy()
  })

  it('with the setting on, there is no warning', async () => {
    await renderAuthentication({ mfa_enabled: true }, { admin: 1, staff: 1, user: 1 })
    await screen.findByText('Enable MFA')
    expect(screen.queryByText(/While this is off/)).toBeNull()
  })

  it('with nobody holding a factor, there is no warning', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 0 })
    await screen.findByText('Enable MFA')
    expect(screen.queryByText(/While this is off/)).toBeNull()
  })

  it('an answer that carries no split is treated as nobody holding a factor', async () => {
    await renderAuthentication({ mfa_enabled: false }, undefined)
    await screen.findByText('Enable MFA')
    expect(screen.queryByText(/While this is off/)).toBeNull()
  })

  it('follows the draft: turning the setting off on the page brings the warning up', async () => {
    await renderAuthentication({ mfa_enabled: true }, { admin: 0, staff: 0, user: 2 })
    expect(screen.queryByText(/While this is off/)).toBeNull()
    await userEvent.click(screen.getByRole('switch', { name: 'Enable MFA' }))
    expect(await screen.findByText(`2 ${WARNING_MANY}`)).toBeTruthy()
  })

  it('says what the setting means in the description, with the holders kept', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 0 })
    const row = (await screen.findByText('Enable MFA')).closest('div.flex')!.parentElement!
    expect(within(row).getByText(/Their factors are kept and asked for again when you turn this back on\./)).toBeTruthy()
  })
})
