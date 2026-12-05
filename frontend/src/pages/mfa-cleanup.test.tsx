import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import { renderWithQuery } from '@/test/render'
import { useAuthStore } from '@/store/auth'
import { RETURN_TO_KEY } from '@/lib/returnTo'
import type { ConnectionView, User } from '@/api/types'

// The standalone cleanup screen a restricted session is kept on: a second step
// the account has now (TOTP and/or a passkey), or ending the sessions that did
// not use MFA. The API is mocked; its shapes are the server's.

const navigate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigate,
}))
vi.mock('@/api/auth', () => ({
  getMe: vi.fn(),
  verifyMFA: vi.fn(),
  logout: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('@/api/passkeys', () => ({
  signInWithPasskey: vi.fn(),
  wasCancelled: (e: unknown) => e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'AbortError'),
}))
vi.mock('@/api/endUnverified', () => ({ endUnverifiedSessions: vi.fn() }))
vi.mock('@/api/connections', () => ({ listMyConnections: vi.fn().mockResolvedValue([]) }))

import { MFACleanupPage } from './MFACleanupPage'
import { getMe, verifyMFA, logout } from '@/api/auth'
import { signInWithPasskey } from '@/api/passkeys'
import { endUnverifiedSessions } from '@/api/endUnverified'
import { listMyConnections } from '@/api/connections'

const BASE: User = {
  id: 'u-1',
  email: 'sam@example.com',
  display_name: 'Sam',
  role: 'staff',
  mfa_enabled: true,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  mfa_cleanup_required: true,
  reauth_methods: ['password', 'totp'],
}

function app(name: string, id: string): ConnectionView {
  return {
    id,
    client_name: name,
    redirect: { kind: 'web', host: 'claude.ai' },
    scopes: ['tickets:read'],
    created_at: '2026-01-01T00:00:00Z',
    expires_at: '2027-01-01T00:00:00Z',
    last_used_at: null,
  }
}

function refusal(status: number, code: string, message: string) {
  return new AxiosError(
    'failed',
    'ERR',
    {} as InternalAxiosRequestConfig,
    {},
    { status, data: { error: { code, message } } } as AxiosResponse,
  )
}

function withUser(over: Partial<User> = {}) {
  vi.mocked(getMe).mockResolvedValue({ ...BASE, ...over })
}

async function open(props: { removedPasskey?: boolean } = {}) {
  const view = renderWithQuery(<MFACleanupPage {...props} />)
  await screen.findByRole('heading', { name: 'Two-step sign-in has changed for this account' })
  return view
}

beforeEach(() => {
  sessionStorage.clear()
  useAuthStore.setState({ user: null })
  vi.mocked(listMyConnections).mockResolvedValue([])
  vi.mocked(endUnverifiedSessions).mockResolvedValue({ sessions_ended: 3, connections_ended: 0, signed_out: false })
})

afterEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
})

describe('the words', () => {
  it('says that this session has not used the account second step, and what to do', async () => {
    withUser()
    await open()
    expect(screen.getByText("This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it.")).toBeTruthy()
    expect(screen.queryByText('You removed the passkey this session signed in with.')).toBeNull()
  })

  it('adds the passkey line when opened with removedPasskey', async () => {
    withUser()
    await open({ removedPasskey: true })
    expect(screen.getByText('You removed the passkey this session signed in with.')).toBeTruthy()
  })
})

describe('Choice 1: verify with the current second step', () => {
  it('offers the code field for an account with an authenticator app', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp'] })
    await open()
    expect(screen.getByRole('heading', { name: 'Verify with your current second step' })).toBeTruthy()
    expect(screen.getByLabelText('Verification code')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Use a passkey' })).toBeNull()
  })

  it('offers only the passkey button for an account with a passkey and no app', async () => {
    withUser({ mfa_enabled: false, reauth_methods: ['password', 'passkey'] })
    await open()
    expect(screen.getByRole('button', { name: 'Use a passkey' })).toBeTruthy()
    expect(screen.queryByLabelText('Verification code')).toBeNull()
  })

  it('offers both when the account has both', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp', 'passkey'] })
    await open()
    expect(screen.getByLabelText('Verification code')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Use a passkey' })).toBeTruthy()
  })

  it('offers neither when the account has no second step to use', async () => {
    withUser({ mfa_enabled: false, reauth_methods: ['password'] })
    await open()
    expect(screen.queryByRole('heading', { name: 'Verify with your current second step' })).toBeNull()
    expect(screen.queryByLabelText('Verification code')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Use a passkey' })).toBeNull()
  })

  it('on a correct code, refreshes the cached user and goes back to where the person was', async () => {
    withUser()
    vi.mocked(verifyMFA).mockResolvedValue(undefined)
    sessionStorage.setItem(RETURN_TO_KEY, '/tickets?page=2')
    await open()
    vi.mocked(getMe).mockResolvedValue({ ...BASE, mfa_cleanup_required: false })
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/tickets?page=2' }))
    expect(verifyMFA).toHaveBeenCalledWith('123456')
    expect(getMe).toHaveBeenCalledTimes(2)
    expect(useAuthStore.getState().user?.mfa_cleanup_required).toBe(false)
  })

  it('on a correct code with nowhere to return to, goes to the dashboard', async () => {
    withUser()
    vi.mocked(verifyMFA).mockResolvedValue(undefined)
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })

  it('on a wrong code, shows an inline error and stays on the page with the code field', async () => {
    withUser()
    vi.mocked(verifyMFA).mockRejectedValue(refusal(401, 'invalid_mfa_code', 'That code is not right.'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '000000')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    expect((await screen.findByRole('alert')).textContent).toContain('That code is not right.')
    expect(navigate).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Verification code')).toBeTruthy()
  })

  it('on a lock, shows the 429 text', async () => {
    withUser()
    vi.mocked(verifyMFA).mockRejectedValue(refusal(429, 'mfa_locked', 'Too many attempts. Try again in 15 minutes.'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '000000')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Too many attempts. Try again in 15 minutes.')
    expect(navigate).not.toHaveBeenCalled()
  })

  it('a passkey that is used goes back to where the person was', async () => {
    withUser({ mfa_enabled: false, reauth_methods: ['password', 'passkey'] })
    vi.mocked(signInWithPasskey).mockResolvedValue(undefined)
    sessionStorage.setItem(RETURN_TO_KEY, '/tickets')
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Use a passkey' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/tickets' }))
    expect(signInWithPasskey).toHaveBeenCalledTimes(1)
  })

  it('a dismissed passkey prompt is a choice, not an error', async () => {
    withUser({ mfa_enabled: false, reauth_methods: ['password', 'passkey'] })
    vi.mocked(signInWithPasskey).mockRejectedValue(new DOMException('dismissed', 'NotAllowedError'))
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Use a passkey' }))
    await waitFor(() => expect(signInWithPasskey).toHaveBeenCalled())
    expect(screen.queryByRole('alert')).toBeNull()
    expect(navigate).not.toHaveBeenCalled()
  })
})

describe('Choice 2: end the sessions that did not use MFA', () => {
  it('lists the connected apps, with Unnamed app for one with no name', async () => {
    withUser()
    vi.mocked(listMyConnections).mockResolvedValue([app('Claude', 'a1'), app('', 'a2')])
    await open()
    const list = await screen.findByRole('list', { name: 'Connected apps' })
    expect(within(list).getByText('Claude')).toBeTruthy()
    expect(within(list).getByText('Unnamed app')).toBeTruthy()
  })

  it('hides the box and the list when there are no apps', async () => {
    withUser()
    vi.mocked(listMyConnections).mockResolvedValue([])
    await open()
    expect(screen.queryByRole('checkbox', { name: 'Also disconnect connected apps' })).toBeNull()
    expect(screen.queryByRole('list', { name: 'Connected apps' })).toBeNull()
  })

  it('the box is unticked, and the helper text appears only when it is ticked', async () => {
    withUser()
    vi.mocked(listMyConnections).mockResolvedValue([app('Claude', 'a1')])
    await open()
    const box = await screen.findByRole('checkbox', { name: 'Also disconnect connected apps' })
    expect((box as HTMLInputElement).checked).toBe(false)
    expect(screen.queryByText(/If you don't recognise one/)).toBeNull()
    const user = userEvent.setup()
    await user.click(box)
    expect((box as HTMLInputElement).checked).toBe(true)
    expect(screen.getByText("If you don't recognise one, or someone else may have used your account, tick this.")).toBeTruthy()
  })

  it('shows the note under the button', async () => {
    withUser()
    await open()
    expect(screen.getByText('This session too. You will sign in again.')).toBeTruthy()
  })

  it('sends no disconnect flag when the box is unticked', async () => {
    withUser()
    vi.mocked(listMyConnections).mockResolvedValue([app('Claude', 'a1')])
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    await waitFor(() => expect(endUnverifiedSessions).toHaveBeenCalledWith({ disconnectApps: false }))
  })

  it('sends the disconnect flag when the box is ticked', async () => {
    withUser()
    vi.mocked(listMyConnections).mockResolvedValue([app('Claude', 'a1')])
    await open()
    const user = userEvent.setup()
    await user.click(await screen.findByRole('checkbox', { name: 'Also disconnect connected apps' }))
    await user.click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    await waitFor(() => expect(endUnverifiedSessions).toHaveBeenCalledWith({ disconnectApps: true }))
  })

  it('when the caller was signed out, goes to the sign-in page', async () => {
    withUser()
    vi.mocked(endUnverifiedSessions).mockResolvedValue({ sessions_ended: 2, connections_ended: 0, signed_out: true })
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/login' }))
    expect(useAuthStore.getState().user).toBeNull()
  })

  it('when the caller was kept, says how many sessions ended', async () => {
    withUser()
    vi.mocked(endUnverifiedSessions).mockResolvedValue({ sessions_ended: 3, connections_ended: 0, signed_out: false })
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    expect(await screen.findByText('Ended 3 sessions.')).toBeTruthy()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('a refusal shows its message', async () => {
    withUser()
    vi.mocked(endUnverifiedSessions).mockRejectedValue(refusal(409, 'no_second_factor', 'Add a second step first.'))
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Add a second step first.')
  })
})

describe('Sign out', () => {
  it('ends this session only, then goes to the sign-in page', async () => {
    withUser()
    await open()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/login' }))
    expect(logout).toHaveBeenCalledTimes(1)
    expect(endUnverifiedSessions).not.toHaveBeenCalled()
  })
})

describe('keyboard and labels', () => {
  it('every control is reachable by Tab and has a name', async () => {
    withUser({ reauth_methods: ['password', 'totp', 'passkey'] })
    vi.mocked(listMyConnections).mockResolvedValue([app('Claude', 'a1')])
    await open()
    const user = userEvent.setup()
    const expected = [
      screen.getByLabelText('Verification code'),
      screen.getByRole('button', { name: 'Verify' }),
      screen.getByRole('button', { name: 'Use a passkey' }),
      await screen.findByRole('checkbox', { name: 'Also disconnect connected apps' }),
      screen.getByRole('button', { name: 'End sessions that did not use MFA' }),
      screen.getByRole('button', { name: 'Sign out' }),
    ]
    for (const el of expected) {
      await user.tab()
      expect(document.activeElement).toBe(el)
    }
  })
})

describe('a session that is not restricted', () => {
  it.each([
    ['says false', false],
    ['leaves the flag out', undefined],
  ])('when /me %s, is taken to the dashboard and not told it has not used its second step', async (_label, flag) => {
    withUser({ mfa_cleanup_required: flag })
    renderWithQuery(<MFACleanupPage />)
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(screen.queryByText("This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it.")).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Two-step sign-in has changed for this account' })).toBeNull()
  })

  it('goes back to the remembered path, not the dashboard', async () => {
    withUser({ mfa_cleanup_required: false })
    sessionStorage.setItem(RETURN_TO_KEY, '/tickets?page=2')
    renderWithQuery(<MFACleanupPage />)
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/tickets?page=2' }))
    expect(navigate).not.toHaveBeenCalledWith({ to: '/dashboard' })
  })

  it('a restricted session is kept on the page', async () => {
    withUser({ mfa_cleanup_required: true })
    await open()
    expect(navigate).not.toHaveBeenCalled()
  })
})

describe('the ended-sessions notice', () => {
  it.each([[1, 'Ended 1 session.'], [2, 'Ended 2 sessions.']])('after %i ended, says %s', async (n, words) => {
    withUser()
    vi.mocked(endUnverifiedSessions).mockResolvedValue({ sessions_ended: n, connections_ended: 0, signed_out: false })
    await open()
    await userEvent.setup().click(screen.getByRole('button', { name: 'End sessions that did not use MFA' }))
    expect(await screen.findByText(words)).toBeTruthy()
  })
})

describe('a role that requires a passkey refuses the code (S1 verify escape)', () => {
  const PK_MSG = 'Your role requires a passkey. Use a passkey to continue, or end the sessions that did not use MFA.'

  it('shows the passkey message after the 403 passkey_required, and no code, and does not navigate', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp', 'passkey'] })
    vi.mocked(verifyMFA).mockRejectedValue(refusal(403, 'passkey_required', 'server text the page must not show'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    expect((await screen.findByRole('alert')).textContent).toBe(PK_MSG)
    expect(document.body.textContent).not.toContain('passkey_required')
    expect(document.body.textContent).not.toContain('server text the page must not show')
    expect(navigate).not.toHaveBeenCalled()
    expect(getMe).toHaveBeenCalledTimes(1)
    expect(verifyMFA).toHaveBeenCalledTimes(1)
  })

  it('hides the code field after that refusal, because a code cannot lift the restriction in this role', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp', 'passkey'] })
    vi.mocked(verifyMFA).mockRejectedValue(refusal(403, 'passkey_required', 'x'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await screen.findByRole('alert')
    expect(screen.queryByLabelText('Verification code')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Verify' })).toBeNull()
  })

  it('keeps the passkey button, which still lifts the restriction and returns the person', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp', 'passkey'] })
    vi.mocked(verifyMFA).mockRejectedValue(refusal(403, 'passkey_required', 'x'))
    vi.mocked(signInWithPasskey).mockResolvedValue(undefined)
    sessionStorage.setItem(RETURN_TO_KEY, '/tickets')
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await screen.findByRole('alert')
    const pk = screen.getByRole('button', { name: 'Use a passkey' })
    expect(pk).toBeTruthy()
    await user.click(pk)
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/tickets' }))
  })

  it('still offers the end-sessions choice after that refusal', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp', 'passkey'] })
    vi.mocked(verifyMFA).mockRejectedValue(refusal(403, 'passkey_required', 'x'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await screen.findByRole('alert')
    expect(screen.getByRole('button', { name: 'End sessions that did not use MFA' })).toBeTruthy()
  })

  it('a wrong code in a role that does not require a passkey still shows the code field', async () => {
    withUser({ mfa_enabled: true, reauth_methods: ['password', 'totp'] })
    vi.mocked(verifyMFA).mockRejectedValue(refusal(401, 'invalid_mfa_code', 'That code is not right.'))
    await open()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Verification code'), '000000')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await screen.findByRole('alert')
    expect(screen.getByLabelText('Verification code')).toBeTruthy()
  })
})
