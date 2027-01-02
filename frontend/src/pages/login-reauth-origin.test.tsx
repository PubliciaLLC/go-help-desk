import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// Two things the 1.3.0 request policy puts on the sign-in page.
//
// 1. A refused SSO re-authentication lands here, on /login, with the session the
//    person still holds. Its two codes have their own words and a way back.
// 2. A POST whose Origin is not BASE_URL's is refused 403 origin_not_allowed,
//    and the message names both origins. It is the operator's problem to fix and
//    the first thing a misconfigured install shows, so it is shown as written.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/api/auth', () => ({
  login: vi.fn(),
  logout: vi.fn(),
  verifyMFA: vi.fn(),
  getMe: vi.fn(),
  changePassword: vi.fn(),
  getSignupStatus: vi.fn().mockResolvedValue({ enabled: false, open_registration: false, saml_enabled: false }),
  getAuthProviders: vi.fn().mockResolvedValue({ providers: [{ name: 'local', enabled: true }] }),
}))
vi.mock('@/api/admin', () => ({ getSiteConfig: vi.fn().mockResolvedValue({}) }))
vi.mock('@/api/passkeys', () => ({ signInWithPasskey: vi.fn(), wasCancelled: () => false }))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { LoginPage } from './LoginPage'
import { login } from '@/api/auth'

function renderAt(search: string) {
  window.history.replaceState({}, '', '/login' + search)
  return renderWithQuery(<LoginPage />)
}

beforeEach(() => sessionStorage.clear())
afterEach(() => {
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('a refused SSO re-authentication', () => {
  it('reauth_not_proved says what happened', async () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/admin/users?page=2')
    renderAt('?error=reauth_not_proved')
    expect((await screen.findByRole('alert')).textContent).toContain('Your identity provider did not confirm a fresh sign-in.')
  })

  it('reauth_wrong_account says what happened', async () => {
    sessionStorage.setItem(RETURN_TO_KEY, '/account')
    renderAt('?error=reauth_wrong_account')
    expect((await screen.findByRole('alert')).textContent).toContain('That is a different account from the one you are signed in with.')
  })

  it.each(['reauth_not_proved', 'reauth_wrong_account'])('%s links back to the page the person was on', async (code) => {
    sessionStorage.setItem(RETURN_TO_KEY, '/admin/users?page=2')
    renderAt(`?error=${code}`)
    const back = await screen.findByRole('link', { name: /back to what you were doing/i })
    expect(back.getAttribute('href')).toBe('/admin/users?page=2')
    // The link is the way out, so it is spent when it is used. jsdom cannot
    // navigate; the default action is cancelled so it does not say so on stderr.
    back.addEventListener('click', (e) => e.preventDefault())
    await userEvent.click(back)
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('links to the dashboard when nothing was remembered', async () => {
    renderAt('?error=reauth_not_proved')
    const back = await screen.findByRole('link', { name: /back to what you were doing/i })
    expect(back.getAttribute('href')).toBe('/dashboard')
  })

  it('does not follow a remembered address that is not a path on this site', async () => {
    sessionStorage.setItem(RETURN_TO_KEY, 'https://evil.example/')
    renderAt('?error=reauth_not_proved')
    const back = await screen.findByRole('link', { name: /back to what you were doing/i })
    expect(back.getAttribute('href')).toBe('/dashboard')
  })

  it('no other refusal offers the link', async () => {
    renderAt('?error=idp_error')
    await screen.findByRole('alert')
    expect(screen.queryByRole('link', { name: /back to what you were doing/i })).toBeNull()
  })
})

describe('passkey_suspect', () => {
  it('says why every session ended, in fixed words', async () => {
    renderAt('?error=passkey_suspect')
    expect((await screen.findByRole('alert')).textContent).toBe(
      "A passkey's signature counter did not advance, which can mean it has been copied. You have been signed out everywhere, and your connected apps were disconnected. Sign in another way, or ask an administrator to remove the key.",
    )
  })
})

describe('origin_not_allowed', () => {
  const MESSAGE =
    'This request came from https://help.example.com but this help desk is configured as https://helpdesk.example.com (BASE_URL). Open it at the configured address, or set BASE_URL to match.'

  it('is shown as the server wrote it', async () => {
    const err = new AxiosError('Request failed with status code 403', '403')
    err.response = { status: 403, data: { error: { code: 'origin_not_allowed', message: MESSAGE } }, statusText: '', headers: {}, config: {} as never }
    vi.mocked(login).mockRejectedValue(err)

    renderAt('')
    await userEvent.type(await screen.findByLabelText('Email'), 'ada@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'pw-pw-pw-pw')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))

    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(MESSAGE))
  })
})
