import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import type { LoginResponse } from '@/api/auth'

// The login codes the OIDC parity programme adds (reuse design stage 0). The
// backend tests in backend/internal/server/sso_oidc_decisions_test.go name each
// one; this file holds the text the page must show for it.

const navigate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigate,
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

vi.mock('@/api/auth', () => ({
  login: vi.fn(),
  verifyMFA: vi.fn(),
  getMe: vi.fn(),
  enrollMFAStart: vi.fn(),
  enrollMFAConfirm: vi.fn(),
  getSignupStatus: vi.fn().mockResolvedValue({ enabled: false, open_registration: false, saml_enabled: false }),
  getAuthProviders: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ getSiteConfig: vi.fn().mockResolvedValue({}) }))
vi.mock('@/api/passkeys', () => ({
  signInWithPasskey: vi.fn(),
  wasCancelled: (e: unknown) => e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'AbortError'),
}))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { LoginPage } from './LoginPage'
import { login, getMe, getAuthProviders } from '@/api/auth'

const USER = {
  id: 'u-1',
  email: 'sam@example.com',
  display_name: 'Sam',
  role: 'staff' as const,
  mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

function answer(over: Partial<LoginResponse>): LoginResponse {
  return { user: USER, mfa_needed: false, passkey_needed: false, mfa_enrollment_needed: false, ...over }
}

function renderAt(search: string) {
  window.history.replaceState({}, '', '/login' + search)
  return renderWithQuery(<LoginPage />)
}

beforeEach(() => {
  vi.mocked(getMe).mockResolvedValue(USER)
  vi.mocked(login).mockResolvedValue(answer({}))
  vi.mocked(getAuthProviders).mockResolvedValue({ providers: [{ name: 'password', enabled: true }] })
})

afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('OIDC login codes', () => {
  // invalid_grant at the token endpoint: the provider would not exchange the
  // code. Not the generic "Something went wrong" (that is internal_error), and
  // not the fallback for an unknown code.
  it('code_rejected has a message of its own', async () => {
    renderAt('?error=code_rejected')
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).not.toBe('Single sign-on did not finish. Please try again, or ask an administrator.')
    expect(alert.textContent).not.toBe('Something went wrong while signing you in. Please try again.')
  })
})

// Under "Require SAML for staff and users" only an administrator may sign in
// through OIDC. The login page cannot tell who is about to sign in, so it keeps
// the button (an OIDC-only administrator needs it) and says who it is for.
describe('the OIDC button under Require SAML', () => {
  it('is plainly labelled when the instance requires SAML', async () => {
    vi.mocked(getAuthProviders).mockResolvedValue({
      providers: [
        { name: 'local', enabled: true },
        { name: 'saml', enabled: true },
        { name: 'oidc', enabled: true },
      ],
      local_admin_only: true,
    })
    renderAt('')
    const button = await screen.findByRole('button', { name: /sign in with oidc/i })
    expect(button.textContent).toMatch(/administrators only/i)
  })

  it('keeps its plain label otherwise', async () => {
    vi.mocked(getAuthProviders).mockResolvedValue({
      providers: [
        { name: 'local', enabled: true },
        { name: 'oidc', enabled: true },
      ],
      local_admin_only: false,
    })
    renderAt('')
    const button = await screen.findByRole('button', { name: /sign in with oidc/i })
    expect(button.textContent).toBe('Sign in with OIDC')
  })

  it('keeps its plain label from a server that does not say', async () => {
    vi.mocked(getAuthProviders).mockResolvedValue({
      providers: [
        { name: 'local', enabled: true },
        { name: 'oidc', enabled: true },
      ],
    })
    renderAt('')
    const button = await screen.findByRole('button', { name: /sign in with oidc/i })
    expect(button.textContent).toBe('Sign in with OIDC')
  })
})
