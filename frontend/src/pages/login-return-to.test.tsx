import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import type { LoginResponse } from '@/api/auth'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// H6: the consent page is reached from another app, and a person who is not
// signed in is sent here first. After any sign-in the page reads and clears
// ghd:return-to and goes there, if (and only if) it is a path on this origin.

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
  getSignupStatus: vi.fn().mockResolvedValue({ enabled: false }),
  getAuthProviders: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ getSiteConfig: vi.fn().mockResolvedValue({}) }))
vi.mock('@/api/passkeys', () => ({
  signInWithPasskey: vi.fn(),
  wasCancelled: () => false,
}))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { LoginPage } from './LoginPage'
import { login, verifyMFA, getMe, getAuthProviders } from '@/api/auth'

const USER = {
  id: 'u-1',
  email: 'sam@example.com',
  display_name: 'Sam',
  role: 'user' as const,
  mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

function answer(over: Partial<LoginResponse> = {}): LoginResponse {
  return { user: USER, mfa_needed: false, passkey_needed: false, mfa_enrollment_needed: false, ...over }
}

async function signIn() {
  renderWithQuery(<LoginPage />)
  await userEvent.type(await screen.findByLabelText('Email'), 'sam@example.com')
  await userEvent.type(screen.getByLabelText('Password'), 'correct horse battery')
  await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
}

beforeEach(() => {
  sessionStorage.clear()
  vi.mocked(getMe).mockResolvedValue(USER)
  vi.mocked(login).mockResolvedValue(answer())
  vi.mocked(getAuthProviders).mockResolvedValue({ providers: [{ name: 'local', enabled: true }] })
})
afterEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
})

describe('after a sign-in', () => {
  it('goes back to the page that was interrupted, query and all, and clears it', async () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc123')
    await signIn()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/connect?request=abc123' }))
    expect(navigate).toHaveBeenCalledTimes(1)
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('goes to the dashboard when nothing was kept', async () => {
    await signIn()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
  })

  it.each([
    ['//evil.example', 'protocol-relative'],
    ['/\\evil.example', 'a backslash'],
    ['/%09', 'an encoded tab'],
    ['/\t/evil.example', 'a raw tab'],
    ['https://evil.example/connect', 'another origin'],
  ])('refuses %j (%s), clears it, and goes to the dashboard', async (bad) => {
    sessionStorage.setItem(RETURN_TO_KEY, bad)
    await signIn()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/dashboard' }))
    expect(navigate).toHaveBeenCalledTimes(1)
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('keeps it through the second-factor step and uses it when that finishes', async () => {
    vi.mocked(login).mockResolvedValue(answer({ mfa_needed: true }))
    vi.mocked(verifyMFA).mockResolvedValue(undefined)
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc123')
    await signIn()
    await userEvent.type(await screen.findByLabelText('Verification code'), '123456')
    expect(navigate).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/connect?request=abc123')
    await userEvent.click(screen.getByRole('button', { name: /verify/i }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ href: '/connect?request=abc123' }))
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('does not read it on a failed sign-in', async () => {
    vi.mocked(login).mockRejectedValue(new Error('nope'))
    sessionStorage.setItem(RETURN_TO_KEY, '/connect?request=abc123')
    await signIn()
    await screen.findByRole('alert')
    expect(navigate).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/connect?request=abc123')
  })
})
