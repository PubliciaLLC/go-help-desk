import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { reauth } from '@/lib/reauth'
import { RETURN_TO_KEY } from '@/lib/returnTo'
import type { User } from '@/api/types'

// "Confirm it's you" (H1/H2 step-up). The server answers 403 reauth_required to
// an action that needs a proof from the last 15 minutes; the dialog offers the
// ways this account has, from GET /me, in the server's order.

vi.mock('@/api/passkeys', async (orig) => {
  const actual = await orig<typeof import('@/api/passkeys')>()
  return { ...actual, signInWithPasskey: vi.fn() }
})

import { signInWithPasskey, wasCancelled } from '@/api/passkeys'
import { ReauthDialog } from './ReauthDialog'

const ME: User = {
  id: 'u-1', email: 'ada@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

let me: Partial<User>
let get: ReturnType<typeof vi.spyOn>
let post: ReturnType<typeof vi.spyOn>
const original = window.location
const assign = vi.fn()

function apiError(status: number, code: string, message: string) {
  const err = new AxiosError('failed', String(status))
  err.response = { status, data: { error: { code, message } }, statusText: '', headers: {}, config: {} as never }
  return err
}

beforeEach(() => {
  me = { reauth_methods: ['password'] }
  assign.mockReset()
  get = vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    url === '/me' ? Promise.resolve({ data: { ...ME, ...me } }) : Promise.resolve({ data: [] })) as never)
  post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined, status: 204 } as never)
  vi.mocked(signInWithPasskey).mockReset().mockResolvedValue(undefined)
  Object.defineProperty(window, 'location', {
    configurable: true, writable: true,
    value: { origin: 'http://localhost', pathname: '/admin/users', search: '?page=2', href: '', assign },
  })
  sessionStorage.clear()
})

afterEach(() => {
  if (reauth.isOpen()) reauth.settle(false)
  vi.restoreAllMocks()
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

async function open() {
  renderWithQuery(<ReauthDialog />)
  let answer!: Promise<boolean>
  act(() => { answer = reauth.request() })
  const dialog = await screen.findByRole('dialog')
  return { dialog, answer }
}

// Radix puts pointer-events: none on the body while a modal is open, so a click
// "outside" is a click on the overlay.
const overlay = () => document.querySelector('.bg-overlay') as HTMLElement

describe('the dialog', () => {
  it('stays away until something asks, and says what it is for', async () => {
    renderWithQuery(<ReauthDialog />)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(get).not.toHaveBeenCalled()

    act(() => { void reauth.request() })
    const dialog = await screen.findByRole('dialog', { name: "Confirm it's you" })
    expect(within(dialog).getByText(/This change needs you to prove who you are again\. It's been more than 15 minutes since you last did\./)).toBeTruthy()
  })

  it('for an action that needs a proof given here, does not offer single sign-on', async () => {
    me = { reauth_methods: ['password', 'sso'], reauth_sso: 'oidc' }
    renderWithQuery(<ReauthDialog />)
    act(() => { void reauth.request({ local: true }) })
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByLabelText('Password')).toBeTruthy()
    expect(within(dialog).getByText(/asks every time/)).toBeTruthy()
    expect(within(dialog).queryByRole('button', { name: /identity provider/ })).toBeNull()

    // The next one is an ordinary one again.
    act(() => reauth.settle(false))
    act(() => { void reauth.request() })
    expect(await screen.findByRole('button', { name: /identity provider/ })).toBeTruthy()
  })

  it('says what to set up when single sign-on is all the account has', async () => {
    me = { reauth_methods: ['sso'], reauth_sso: 'oidc' }
    renderWithQuery(<ReauthDialog />)
    act(() => { void reauth.request({ local: true }) })
    expect(await screen.findByText(/Set up a passkey or an authenticator app/)).toBeTruthy()
  })

  it('reads the methods from GET /me when it opens, not from what it knew at sign-in', async () => {
    me = { reauth_methods: ['totp'] }
    const { dialog } = await open()
    expect(await within(dialog).findByLabelText('Code from your authenticator app')).toBeTruthy()
    expect(get).toHaveBeenCalledWith('/me')
  })

  it('password: sends it to /me/reauth, closes and lets the refused request go again', async () => {
    const { dialog, answer } = await open()
    const field = await within(dialog).findByLabelText('Password')
    await userEvent.type(field, 'correct horse')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/reauth', { password: 'correct horse' }))
    await expect(answer).resolves.toBe(true)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('password: a wrong one is said in the dialog, which stays', async () => {
    post.mockRejectedValueOnce(apiError(400, 'invalid_current_password', 'The password is wrong.'))
    const { dialog } = await open()
    await userEvent.type(await within(dialog).findByLabelText('Password'), 'nope')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))

    expect((await within(dialog).findByRole('alert')).textContent).toBe('The password is wrong.')
    expect(reauth.isOpen()).toBe(true)
    expect((within(dialog).getByLabelText('Password') as HTMLInputElement).value).toBe('nope')
  })

  it('puts the cursor in the first field', async () => {
    const { dialog } = await open()
    const field = await within(dialog).findByLabelText('Password')
    await waitFor(() => expect(document.activeElement).toBe(field))
  })

  it('offers what the server lists, in its order', async () => {
    me = { reauth_methods: ['totp', 'passkey', 'password'] }
    const { dialog } = await open()
    const code = await within(dialog).findByLabelText('Code from your authenticator app')
    const passkey = within(dialog).getByRole('button', { name: 'Use a passkey' })
    const pw = within(dialog).getByLabelText('Password')
    expect(code.compareDocumentPosition(passkey) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(passkey.compareDocumentPosition(pw) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('does not offer what the server left out', async () => {
    me = { reauth_methods: ['totp', 'passkey'] }
    const { dialog } = await open()
    await within(dialog).findByLabelText('Code from your authenticator app')
    expect(within(dialog).queryByLabelText('Password')).toBeNull()
    expect(within(dialog).queryByRole('button', { name: /sign in again/i })).toBeNull()
  })

  it('totp: verifies the code with the route the account page already uses', async () => {
    me = { reauth_methods: ['totp'] }
    const { dialog, answer } = await open()
    await userEvent.type(await within(dialog).findByLabelText('Code from your authenticator app'), '123456')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Verify' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/auth/local/mfa/verify', { code: '123456' }))
    await expect(answer).resolves.toBe(true)
  })

  it('totp: a wrong code is said in the dialog', async () => {
    me = { reauth_methods: ['totp'] }
    post.mockRejectedValueOnce(apiError(401, 'invalid_mfa_code', 'That code is not right.'))
    const { dialog } = await open()
    await userEvent.type(await within(dialog).findByLabelText('Code from your authenticator app'), '000000')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Verify' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('That code is not right.')
    expect(reauth.isOpen()).toBe(true)
  })

  it('passkey: runs the existing ceremony', async () => {
    me = { reauth_methods: ['passkey'] }
    const { dialog, answer } = await open()
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Use a passkey' }))
    await waitFor(() => expect(signInWithPasskey).toHaveBeenCalled())
    await expect(answer).resolves.toBe(true)
  })

  it('passkey: dismissing the browser prompt is not an error', async () => {
    me = { reauth_methods: ['passkey'] }
    const cancelled = new DOMException('cancelled', 'NotAllowedError')
    expect(wasCancelled(cancelled)).toBe(true)
    vi.mocked(signInWithPasskey).mockRejectedValueOnce(cancelled)
    const { dialog } = await open()
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Use a passkey' }))
    await waitFor(() => expect(signInWithPasskey).toHaveBeenCalled())
    expect(within(dialog).queryByRole('alert')).toBeNull()
    expect(reauth.isOpen()).toBe(true)
  })

  // The login page names no friendlier provider than "OIDC" or "SAML", so the
  // button says what it is, not a protocol the person may not know.
  it.each(['oidc', 'saml'] as const)(
    'sso: %s goes to the provider the account named, remembering the page',
    async (which) => {
      me = { reauth_methods: ['sso'], reauth_sso: which }
      const { dialog } = await open()
      await userEvent.click(await within(dialog).findByRole('button', { name: 'Sign in again with your identity provider' }))
      expect(assign).toHaveBeenCalledWith(`/api/v1/auth/${which}/login?reauth=1`)
      expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe('/admin/users?page=2')
    },
  )

  it('sso: with no reauth_sso it does not guess a provider', async () => {
    me = { reauth_methods: ['sso', 'password'] }
    const { dialog } = await open()
    await within(dialog).findByLabelText('Password')
    expect(within(dialog).queryByRole('button', { name: /sign in again/i })).toBeNull()
  })

  it.each(['okta', '', 'OIDC', '../x'])('sso: a provider the SPA does not know (%j) is not offered or followed', async (name) => {
    me = { reauth_methods: ['sso', 'password'], reauth_sso: name as never }
    const { dialog } = await open()
    await within(dialog).findByLabelText('Password')
    expect(within(dialog).queryByRole('button', { name: /sign in again/i })).toBeNull()
    expect(assign).not.toHaveBeenCalled()
  })

  it('ignores a method it does not know, and says it cannot confirm when none is left', async () => {
    me = { reauth_methods: ['webauthn', 'password'] as never }
    const first = await open()
    expect(await within(first.dialog).findByLabelText('Password')).toBeTruthy()
    expect(first.dialog.querySelectorAll('form')).toHaveLength(1)
    act(() => reauth.settle(false))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    me = { reauth_methods: ['webauthn'] as never }
    act(() => { void reauth.request() })
    expect(await screen.findByText(/You can't confirm it's you from here/)).toBeTruthy()
  })

  it('offers a method listed twice once, with no duplicate keys', async () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    me = { reauth_methods: ['password', 'totp', 'password', 'totp'] }
    const { dialog } = await open()
    await within(dialog).findByLabelText('Password')
    expect(dialog.querySelectorAll('input[type=password]')).toHaveLength(1)
    expect(within(dialog).getAllByLabelText('Code from your authenticator app')).toHaveLength(1)
    expect(errors.mock.calls.filter((c) => String(c[0]).includes('same key'))).toHaveLength(0)
  })

  // The proof goes through while the dialog is gone, and the refused requests
  // are rejected for nothing: an outside click or Escape waits for the check.
  it('does not close on an outside click or Escape while the password is being checked', async () => {
    let finish!: () => void
    post.mockImplementationOnce(() => new Promise((resolve) => { finish = () => resolve({ data: undefined, status: 204 }) }))
    const { dialog, answer } = await open()
    await userEvent.type(await within(dialog).findByLabelText('Password'), 'pw')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
    await waitFor(() => expect(post).toHaveBeenCalled())

    await userEvent.keyboard('{Escape}')
    await userEvent.click(overlay())
    expect(reauth.isOpen()).toBe(true)
    expect(screen.queryByRole('dialog')).not.toBeNull()

    finish()
    await expect(answer).resolves.toBe(true)
  })

  it('closes on an outside click when nothing is running', async () => {
    const { dialog, answer } = await open()
    await within(dialog).findByLabelText('Password')
    await userEvent.click(overlay())
    await expect(answer).resolves.toBe(false)
  })

  it('with no way to prove it, says so and names the way out', async () => {
    me = { reauth_methods: [] }
    const { dialog } = await open()
    // `server unlock` is set in code type, so the sentence spans two elements.
    const note = await within(dialog).findByText(/You can't confirm it's you from here/)
    expect(note.textContent).toBe(
      "You can't confirm it's you from here. Ask another administrator, or have the server's operator run server unlock for your account.",
    )
    expect(within(note).getByText('server unlock').tagName).toBe('CODE')
    expect(within(dialog).queryByLabelText('Password')).toBeNull()
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeTruthy()
  })

  it('cancel gives the original refusal back', async () => {
    const { dialog, answer } = await open()
    await within(dialog).findByLabelText('Password')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await expect(answer).resolves.toBe(false)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('Escape cancels', async () => {
    const { dialog, answer } = await open()
    await within(dialog).findByLabelText('Password')
    await userEvent.keyboard('{Escape}')
    await expect(answer).resolves.toBe(false)
  })

  it('when /me cannot be read it says so and can still be cancelled', async () => {
    get.mockRejectedValue(apiError(500, 'internal_error', 'Something went wrong.'))
    const { dialog, answer } = await open()
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Something went wrong.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await expect(answer).resolves.toBe(false)
  })

  it('asks /me again the next time, since the methods can change', async () => {
    const first = await open()
    await within(first.dialog).findByLabelText('Password')
    act(() => reauth.settle(false))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    me = { reauth_methods: ['totp'] }
    act(() => { void reauth.request() })
    expect(await screen.findByLabelText('Code from your authenticator app')).toBeTruthy()
    expect(get.mock.calls.filter((c: unknown[]) => c[0] === '/me')).toHaveLength(2)
  })
})
