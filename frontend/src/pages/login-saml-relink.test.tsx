import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import type { LoginResponse } from '@/api/auth'

// SAML, step 2: an administrator who has a help desk password is not relinked on
// the identity provider's word. The server parks the new NameID and sends the
// browser to /login?sso_step=saml_relink. The page shows the ordinary form with
// a line saying why, and once the sign-in is finished (password, second step,
// new password) asks the server to link the parked identity.

const navigate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigate,
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

vi.mock('@/api/auth', () => ({
  login: vi.fn(),
  logout: vi.fn(),
  verifyMFA: vi.fn(),
  getMe: vi.fn(),
  changePassword: vi.fn(),
  confirmSAMLRelink: vi.fn(),
  enrollMFAStart: vi.fn(),
  enrollMFAConfirm: vi.fn(),
  getSignupStatus: vi.fn().mockResolvedValue({ enabled: false, open_registration: false, saml_enabled: false }),
  getAuthProviders: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ getSiteConfig: vi.fn().mockResolvedValue({}) }))
vi.mock('@/api/passkeys', () => ({
  signInWithPasskey: vi.fn(),
  addPasskey: vi.fn(),
  browserSupportsPasskeys: () => true,
  wasCancelled: () => false,
}))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { LoginPage } from './LoginPage'
import { login, logout, getMe, verifyMFA, changePassword, confirmSAMLRelink, getAuthProviders } from '@/api/auth'

const USER = {
  id: 'u-1',
  email: 'admin@example.com',
  display_name: 'Ada',
  role: 'admin' as const,
  mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

function answer(over: Partial<LoginResponse>): LoginResponse {
  return { user: USER, mfa_needed: false, passkey_needed: false, mfa_enrollment_needed: false, ...over }
}

function apiError(status: number, code: string, message = 'server words that must never be shown') {
  return { isAxiosError: true, message, response: { status, data: { error: { code, message } } } }
}

const PROMPT = /confirm it is you with your help desk password to link your new single sign-on identity/i

async function submitPassword() {
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText(/email/i), 'admin@example.com')
  await user.type(screen.getByLabelText(/password/i), 'correct horse')
  await user.click(screen.getByRole('button', { name: /^sign in$/i }))
  return user
}

function renderAt(search: string) {
  window.history.replaceState({}, '', '/login' + search)
  return renderWithQuery(<LoginPage />)
}

beforeEach(() => {
  vi.mocked(getMe).mockResolvedValue(USER)
  vi.mocked(login).mockResolvedValue(answer({}))
  vi.mocked(logout).mockResolvedValue(undefined)
  vi.mocked(confirmSAMLRelink).mockResolvedValue(undefined)
  vi.mocked(getAuthProviders).mockResolvedValue({
    providers: [{ name: 'local', enabled: true }, { name: 'saml', enabled: true }, { name: 'oidc', enabled: true }],
  })
})

afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('the relink prompt', () => {
  it('says why, hides the single sign-on buttons and offers Start over', async () => {
    renderAt('?sso_step=saml_relink')
    expect(await screen.findByText(PROMPT)).toBeTruthy()
    expect(screen.getByLabelText(/password/i)).toBeTruthy()
    expect(screen.getByText(/choose start over/i)).toBeTruthy()
    await waitFor(() => expect(getAuthProviders).toHaveBeenCalled())
    expect(screen.queryByRole('link', { name: /sign in with saml/i })).toBeNull()
    expect(screen.queryByRole('button', { name: /sign in with oidc/i })).toBeNull()
    expect(screen.getByRole('button', { name: /start over/i })).toBeTruthy()
  })

  it('Start over signs out and returns the ordinary form', async () => {
    const user = userEvent.setup()
    renderAt('?sso_step=saml_relink')
    await user.click(await screen.findByRole('button', { name: /start over/i }))
    await waitFor(() => expect(logout).toHaveBeenCalled())
    await waitFor(() => expect(screen.queryByText(PROMPT)).toBeNull())
    expect(window.location.search).not.toContain('sso_step')
    expect(await screen.findByRole('link', { name: /sign in with saml/i })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /start over/i })).toBeNull()

    // And a sign-in from here is an ordinary one: nothing is linked.
    await submitPassword()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(confirmSAMLRelink).not.toHaveBeenCalled()
  })

  it('an unknown sso_step is still ignored', async () => {
    renderAt('?sso_step=saml_relinkk')
    expect(await screen.findByLabelText(/password/i)).toBeTruthy()
    expect(screen.queryByText(PROMPT)).toBeNull()
    await submitPassword()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(confirmSAMLRelink).not.toHaveBeenCalled()
  })
})

describe('linking after the sign-in', () => {
  it('links before navigating when the password owes nothing', async () => {
    renderAt('?sso_step=saml_relink')
    await screen.findByText(PROMPT)
    await submitPassword()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(confirmSAMLRelink).toHaveBeenCalledTimes(1)
    expect(vi.mocked(confirmSAMLRelink).mock.invocationCallOrder[0]).toBeLessThan(navigate.mock.invocationCallOrder[0])
  })

  it('verifies the code first, and links after it', async () => {
    vi.mocked(login).mockResolvedValue(answer({ mfa_needed: true }))
    vi.mocked(verifyMFA).mockResolvedValue({})
    renderAt('?sso_step=saml_relink')
    await screen.findByText(PROMPT)
    const user = await submitPassword()
    await user.type(await screen.findByLabelText(/verification code/i), '123456')
    expect(confirmSAMLRelink).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: /verify/i }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(verifyMFA).toHaveBeenCalledWith('123456')
    expect(vi.mocked(verifyMFA).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(confirmSAMLRelink).mock.invocationCallOrder[0])
    expect(confirmSAMLRelink).toHaveBeenCalledTimes(1)
  })

  it('links after the new password', async () => {
    vi.mocked(login).mockResolvedValue(answer({ password_change_required: true }))
    vi.mocked(changePassword).mockResolvedValue(undefined)
    renderAt('?sso_step=saml_relink')
    await screen.findByText(PROMPT)
    const user = await submitPassword()
    await user.type(await screen.findByLabelText(/^new password/i), 'a brand new password')
    await user.type(screen.getByLabelText(/confirm new password/i), 'a brand new password')
    expect(confirmSAMLRelink).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: /change password/i }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(confirmSAMLRelink).toHaveBeenCalledTimes(1)
  })
})

describe('a refused link', () => {
  it.each([
    [409, 'saml_relink_not_pending',
      'The new single sign-on identity was not linked: the request expired or changed. Sign in with single sign-on again to retry.'],
    [403, 'saml_relink_wrong_account',
      'You signed in as a different account from the one your identity provider named, so nothing was linked.'],
    [403, 'domain_not_allowed', 'Accounts from your email domain cannot sign in here.'],
    [403, 'saml_relink_needs_password',
      'The new single sign-on identity was not linked. Sign in with single sign-on again to retry.'],
    [500, 'internal_error',
      'The new single sign-on identity was not linked. Sign in with single sign-on again to retry.'],
  ])('%i %s shows a fixed message and Continue', async (status, code, text) => {
    vi.mocked(confirmSAMLRelink).mockRejectedValue(apiError(status, code))
    renderAt('?sso_step=saml_relink')
    await screen.findByText(PROMPT)
    const user = await submitPassword()

    expect(await screen.findByText(text)).toBeTruthy()
    expect(screen.queryByText(/server words that must never be shown/i)).toBeNull()
    expect(navigate).not.toHaveBeenCalled()

    // The person is signed in locally, so Continue goes where a sign-in goes.
    await user.click(screen.getByRole('button', { name: /^continue$/i }))
    expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' })
    expect(confirmSAMLRelink).toHaveBeenCalledTimes(1)
  })
})
