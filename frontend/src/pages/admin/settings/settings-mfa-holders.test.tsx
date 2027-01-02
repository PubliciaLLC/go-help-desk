import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// S1, the Authentication page's count (section 6.2, commit 2, World B): how
// many people hold a second step. Shown whatever the setting says, because a
// holder is asked at every password sign-in either way. The turning-off line
// shows only when the stored value is on and the draft is off.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { AuthenticationSettingsPage } from './AuthenticationSettingsPage'

const COUNT_MANY = 'people have set up an authenticator app or a passkey. They are asked for it at every password sign-in, whether this is on or off.'
const COUNT_ONE = 'person has set up an authenticator app or a passkey. They are asked for it at every password sign-in, whether this is on or off.'
const TURNING_OFF = 'Turning this off: people who have not set up a second step will no longer be made to. People who have one are still asked for it.'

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
  it('with the setting off and three holders, says so and gives the split by role', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 1, staff: 1, user: 1 })
    expect(await screen.findByText(`3 ${COUNT_MANY}`)).toBeTruthy()
    expect(screen.getByText('Administrators 1, staff 1, requesters 1')).toBeTruthy()
  })

  it('a single holder is said in the singular', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 1 })
    expect(await screen.findByText(`1 ${COUNT_ONE}`)).toBeTruthy()
  })

  it('with the setting on, the count is still shown', async () => {
    await renderAuthentication({ mfa_enabled: true }, { admin: 1, staff: 1, user: 1 })
    expect(await screen.findByText(`3 ${COUNT_MANY}`)).toBeTruthy()
  })

  it('with nobody holding a second step, there is no count', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 0 })
    await screen.findByText('Require a second step')
    expect(screen.queryByText(/whether this is on or off/)).toBeNull()
  })

  it('an answer that carries no split is treated as nobody holding one', async () => {
    await renderAuthentication({ mfa_enabled: false }, undefined)
    await screen.findByText('Require a second step')
    expect(screen.queryByText(/whether this is on or off/)).toBeNull()
  })

  it('turning the setting off on the page, from stored on, brings the turning-off line up', async () => {
    await renderAuthentication({ mfa_enabled: true }, { admin: 0, staff: 0, user: 2 })
    expect(screen.queryByText(TURNING_OFF)).toBeNull()
    await userEvent.click(screen.getByRole('switch', { name: 'Require a second step' }))
    expect(await screen.findByText(TURNING_OFF)).toBeTruthy()
  })

  it('with the setting stored off, the turning-off line is never shown', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 2 })
    await screen.findByText('Require a second step')
    expect(screen.queryByText(TURNING_OFF)).toBeNull()
  })

  it('says in the description that holders are always asked, and that SSO is not affected', async () => {
    await renderAuthentication({ mfa_enabled: false }, { admin: 0, staff: 0, user: 0 })
    const row = (await screen.findByText('Require a second step')).closest('div.flex')!.parentElement!
    expect(within(row).getByText(/Single sign-on is not affected\./)).toBeTruthy()
    expect(within(row).getByText(/are always asked for it when they sign in with a password\./)).toBeTruthy()
  })
})
