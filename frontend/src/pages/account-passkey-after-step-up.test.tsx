import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { REGISTRATION_MAX_AGE_MS, type Passkey } from '@/api/passkeys'
import { reauth } from '@/lib/reauth'
import { useAuthStore } from '@/store/auth'

// #632. After a step-up, adding a passkey waits for a click of its own: Safari
// refuses a WebAuthn prompt that is not started from a user gesture. These
// tests drive the Account page through the REAL API client (only the network
// is replaced, and the browser's credentials API), so the reauth interceptor,
// the session-rotation counter and the held options are all in the path.
// Nothing here mocks @/api/passkeys or @/api/auth.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/account' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'

type Answer = { status: number; data?: unknown }

const OPTIONS = {
  publicKey: {
    challenge: 'AQIDBA',
    rp: { id: 'localhost', name: 'Help Desk' },
    user: { id: 'BQYHCA', name: 'sam@example.com', displayName: 'Sam' },
    pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
  },
}
// The options the server returns for the start sent again after "Confirm it's you": a different
// challenge, so a test can tell which options the click used.
const OPTIONS_AFTER_PROOF = {
  publicKey: { ...OPTIONS.publicKey, challenge: 'BQYHCA' },
}
const MFA_REQUIRED: Answer = { status: 403, data: { error: { code: 'mfa_required', message: 'verify first' } } }
const RECENT_PROOF: Answer = { status: 403, data: { error: { code: 'reauth_required', message: 'Confirm it\'s you' } } }
const KEY: Passkey = {
  id: 'pk-1', name: 'iPhone', transports: ['internal'], backup_eligible: true, backup_state: true,
  created_at: '2026-09-01T10:00:00Z', last_used_at: null,
}

// What the server answers, per request, in order. Each test sets the queues it needs.
let startAnswers: Answer[]
// What a start answers once startAnswers is used up. A test that needs every start refused sets it.
let startDefault: Answer
let finishAnswers: Answer[]
let keys: Passkey[]
let calls: Array<{ method: string; url: string }>
let create: ReturnType<typeof vi.fn>

const originalAdapter = api.defaults.adapter

function answer(config: InternalAxiosRequestConfig): Answer {
  const method = (config.method ?? 'get').toLowerCase()
  const url = config.url ?? ''
  if (method === 'post' && url === '/me/passkeys/register/start') return startAnswers.shift() ?? startDefault
  if (method === 'post' && url.startsWith('/me/passkeys/register/finish')) {
    return finishAnswers.shift() ?? { status: 200, data: { sessions_ended: 0 } }
  }
  if (method === 'post' && url === '/auth/local/mfa/verify') return { status: 204, data: '' }
  if (method === 'delete' && url.startsWith('/me/passkeys/')) return { status: 200, data: { sessions_ended: 0 } }
  if (url === '/me/passkeys') return { status: 200, data: keys }
  return { status: 200, data: [] }
}

beforeEach(() => {
  startAnswers = []
  startDefault = { status: 200, data: OPTIONS }
  finishAnswers = []
  keys = []
  calls = []
  api.defaults.adapter = async (config) => {
    calls.push({ method: (config.method ?? 'get').toLowerCase(), url: config.url ?? '' })
    const a = answer(config)
    const response = { data: a.data ?? {}, status: a.status, statusText: '', headers: {}, config }
    if (a.status >= 400) {
      throw new AxiosError('failed', String(a.status), config, null, response as never)
    }
    return response as never
  }
  // The browser's side: a passkey-capable browser whose create prompt succeeds.
  Object.defineProperty(window, 'PublicKeyCredential', {
    value: function PublicKeyCredential() {},
    configurable: true,
    writable: true,
  })
  create = vi.fn(async () => ({
    id: 'Y3JlZC1pZA',
    rawId: new Uint8Array([9, 10]).buffer,
    type: 'public-key',
    response: {
      clientDataJSON: new Uint8Array([11]).buffer,
      attestationObject: new Uint8Array([13]).buffer,
      getTransports: () => ['internal'],
    },
  }))
  Object.defineProperty(navigator, 'credentials', { value: { create, get: vi.fn() }, configurable: true })
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam', role: 'staff', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

afterEach(() => {
  vi.useRealTimers()
  api.defaults.adapter = originalAdapter
  if (reauth.isOpen()) reauth.settle(false)
  delete (window as unknown as Record<string, unknown>).PublicKeyCredential
  delete (navigator as unknown as Record<string, unknown>).credentials
})

const flush = async () => {
  await new Promise((r) => setTimeout(r, 0))
  await new Promise((r) => setTimeout(r, 0))
}
const startCount = () => calls.filter((c) => c.url === '/me/passkeys/register/start').length
const finishUrls = () => calls.filter((c) => c.url.startsWith('/me/passkeys/register/finish')).map((c) => c.url)

/** Types a name, clicks Add, and verifies the step-up; returns the verified button. */
async function stepUpThroughAdd(user: ReturnType<typeof userEvent.setup>) {
  startAnswers = [MFA_REQUIRED]
  renderWithQuery(<AccountPage />)
  await screen.findByText(keys.length ? 'iPhone' : 'No passkeys yet.')
  await user.type(screen.getByLabelText('Name this key'), 'Work laptop')
  await user.click(screen.getByRole('button', { name: 'Add a passkey' }))
  const panel = await screen.findByRole('group', { name: 'Verify your second factor' })
  await user.type(within(panel).getByLabelText('Code from your authenticator app'), '123456')
  await user.click(within(panel).getByRole('button', { name: 'Verify' }))
  return screen.findByRole('button', { name: 'Verified, add the passkey' })
}

/** The status line under the add form: always mounted, so it is found by its place after the form. */
function statusLine(): HTMLElement | null {
  const form = screen.getByRole('button', { name: 'Add a passkey' }).closest('form')
  return form?.nextElementSibling?.querySelector<HTMLElement>('[role="status"]') ?? null
}

/** Moves the clock past the held options' lifetime, which re-renders the label. */
function expireHeldOptions() {
  act(() => {
    vi.advanceTimersByTime(REGISTRATION_MAX_AGE_MS + 1000)
  })
}

describe('adding a passkey after a step-up (#632)', () => {
  it('an old session opens no "Confirm it\'s you" on page load', async () => {
    // The proof is older than 15 minutes, and EVERY start is refused for it: a fetch made on load
    // would open the dialog, which is what this test must catch.
    startDefault = RECENT_PROOF
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    await flush()
    expect(startCount()).toBe(0)
    expect(reauth.isOpen()).toBe(false)
  })

  it('after a step-up it fetches the options once, and the click creates the key before anything is awaited', async () => {
    const user = userEvent.setup()
    const button = await stepUpThroughAdd(user)
    expect(startCount()).toBe(2)
    expect(create).not.toHaveBeenCalled()

    fireEvent.click(button)
    // No await between the click and the browser: create has already run.
    expect(create).toHaveBeenCalledTimes(1)
    expect(startCount()).toBe(2)

    await waitFor(() => expect(finishUrls()).toEqual(['/me/passkeys/register/finish?name=Work%20laptop']))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull())
    expect((screen.getByLabelText('Name this key') as HTMLInputElement).value).toBe('')
  })

  it('the focus moves to the new button, and the panel says what happened', async () => {
    const user = userEvent.setup()
    const button = await stepUpThroughAdd(user)
    await waitFor(() => expect(document.activeElement).toBe(button))
    expect(screen.getByText('You are verified. Click the button to add the passkey.').getAttribute('role')).toBe('status')
  })

  it('the status line is in the page before any panel opens, and the panel text fills that same node', async () => {
    const user = userEvent.setup()
    startAnswers = [MFA_REQUIRED]
    renderWithQuery(<AccountPage />)
    await screen.findByText(keys.length ? 'iPhone' : 'No passkeys yet.')
    const before = statusLine()
    expect(before).not.toBeNull()
    expect(before?.textContent).toBe('')

    await user.type(screen.getByLabelText('Name this key'), 'Work laptop')
    await user.click(screen.getByRole('button', { name: 'Add a passkey' }))
    const panel = await screen.findByRole('group', { name: 'Verify your second factor' })
    await user.type(within(panel).getByLabelText('Code from your authenticator app'), '123456')
    await user.click(within(panel).getByRole('button', { name: 'Verify' }))
    await screen.findByRole('button', { name: 'Verified, add the passkey' })
    expect(statusLine()).toBe(before)
    expect(before?.textContent).toBe('You are verified. Click the button to add the passkey.')
  })

  it('options older than the challenge allows are not used: the button prepares again, and the next click adds', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
    await stepUpThroughAdd(user)
    expireHeldOptions()

    await user.click(screen.getByRole('button', { name: 'Prepare again' }))
    await waitFor(() => expect(startCount()).toBe(3))
    expect(create).not.toHaveBeenCalled()
    const fresh = await screen.findByRole('button', { name: 'Verified, add the passkey' })
    await waitFor(() => expect(document.activeElement).toBe(fresh))

    fireEvent.click(fresh)
    expect(create).toHaveBeenCalledTimes(1)
    expect(startCount()).toBe(3)
  })

  it('removing a key after the step-up makes the held options unusable', async () => {
    keys = [KEY]
    const user = userEvent.setup()
    await stepUpThroughAdd(user)

    await user.click(screen.getByRole('button', { name: 'Remove iPhone' }))
    keys = []
    await user.click(await screen.findByRole('button', { name: 'Remove' }))
    const prepare = await screen.findByRole('button', { name: 'Prepare again' })
    const before = startCount()

    await user.click(prepare)
    await waitFor(() => expect(startCount()).toBe(before + 1))
    expect(create).not.toHaveBeenCalled()
  })

  it('a password change after the step-up makes the held options unusable at the click', async () => {
    // The password change rotates the session in another section of the page.
    // PasskeySection does not re-render for it, so the click must check again.
    const user = userEvent.setup()
    await stepUpThroughAdd(user)
    await user.type(screen.getByLabelText('Current password'), 'old-pass-1')
    await user.type(screen.getByLabelText('New password'), 'new-pass-2')
    await user.type(screen.getByLabelText('Confirm new password'), 'new-pass-2')
    await user.click(screen.getByRole('button', { name: 'Change password' }))
    await screen.findByText('Password changed.')
    const before = startCount()

    await user.click(screen.getByRole('button', { name: 'Verified, add the passkey' }))
    await waitFor(() => expect(startCount()).toBe(before + 1))
    expect(create).not.toHaveBeenCalled()

    const fresh = await screen.findByRole('button', { name: 'Verified, add the passkey' })
    await waitFor(() => expect(document.activeElement).toBe(fresh))
    fireEvent.click(fresh)
    expect(create).toHaveBeenCalledTimes(1)
    expect(startCount()).toBe(before + 1)
  })

  it('a refusal on the click says so and keeps the button, with the same options', async () => {
    const user = userEvent.setup()
    const button = await stepUpThroughAdd(user)
    create.mockRejectedValueOnce(new DOMException('', 'NotAllowedError'))

    fireEvent.click(button)
    expect((await screen.findByRole('alert')).textContent).toBe("The browser didn't create the passkey. Try again.")
    expect(screen.queryByRole('group', { name: 'Verify your second factor' })).toBeNull()
    const again = screen.getByRole('button', { name: 'Verified, add the passkey' })

    fireEvent.click(again)
    expect(create).toHaveBeenCalledTimes(2)
    expect(startCount()).toBe(2)
    await waitFor(() => expect(finishUrls()).toHaveLength(1))
  })

  it('a factor lost before the click brings the verify panel back', async () => {
    const user = userEvent.setup()
    const button = await stepUpThroughAdd(user)
    finishAnswers = [MFA_REQUIRED]

    fireEvent.click(button)
    expect(await screen.findByRole('group', { name: 'Verify your second factor' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull()
  })

  it('a factor lost before Prepare again brings the verify panel back', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
    await stepUpThroughAdd(user)
    startAnswers.push(MFA_REQUIRED)
    expireHeldOptions()

    await user.click(screen.getByRole('button', { name: 'Prepare again' }))
    expect(await screen.findByRole('group', { name: 'Verify your second factor' })).toBeTruthy()
  })

  it('a failed fetch after the step-up shows why and offers Prepare again', async () => {
    const user = userEvent.setup()
    startAnswers = [MFA_REQUIRED, { status: 503, data: { error: { code: 'internal_error', message: 'try later' } } }]
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    await user.type(screen.getByLabelText('Name this key'), 'Work laptop')
    await user.click(screen.getByRole('button', { name: 'Add a passkey' }))
    const panel = await screen.findByRole('group', { name: 'Verify your second factor' })
    await user.type(within(panel).getByLabelText('Code from your authenticator app'), '123456')
    await user.click(within(panel).getByRole('button', { name: 'Verify' }))

    expect((await screen.findByRole('alert')).textContent).toBe('try later')
    const prepare = await screen.findByRole('button', { name: 'Prepare again' })
    await waitFor(() => expect(document.activeElement).toBe(prepare))
  })

  it('Cancel closes the panel and sends nothing', async () => {
    const user = userEvent.setup()
    await stepUpThroughAdd(user)
    const before = calls.length

    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull()
    await flush()
    expect(calls.length).toBe(before)
  })
})

/**
 * A plain add whose start is refused for an old proof: the "Confirm it's you" dialog opens
 * (the first start answers reauth_required), and the test answers it `proved`.
 */
async function addThroughDialog(user: ReturnType<typeof userEvent.setup>, proved: boolean) {
  // The first refusal is resent once without asking (the rotation it was counted against has
  // settled, so it is "old news"); the second asks the dialog. Only the answer after a proof is 200.
  startAnswers = [RECENT_PROOF, RECENT_PROOF, { status: 200, data: OPTIONS_AFTER_PROOF }]
  renderWithQuery(<AccountPage />)
  await screen.findByText('No passkeys yet.')
  await user.type(screen.getByLabelText('Name this key'), 'Work laptop')
  await user.click(screen.getByRole('button', { name: 'Add a passkey' }))
  await waitFor(() => expect(reauth.isOpen()).toBe(true))
  act(() => reauth.settle(proved))
}

describe('adding a passkey when a proof is needed first (#632)', () => {
  it('after "Confirm it\'s you" the options are held: create waits for the click, then runs once with the resent options', async () => {
    const user = userEvent.setup()
    await addThroughDialog(user, true)
    const button = await screen.findByRole('button', { name: 'Verified, add the passkey' })
    expect(startCount()).toBe(3)
    expect(create).not.toHaveBeenCalled()
    await waitFor(() => expect(document.activeElement).toBe(button))
    expect(screen.getByText('You are verified. Click the button to add the passkey.').getAttribute('role')).toBe('status')

    fireEvent.click(button)
    expect(create).toHaveBeenCalledTimes(1)
    expect(Array.from(new Uint8Array(create.mock.calls[0][0].publicKey.challenge))).toEqual([5, 6, 7, 8])
    expect(startCount()).toBe(3)
    await waitFor(() => expect(finishUrls()).toEqual(['/me/passkeys/register/finish?name=Work%20laptop']))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull())
  })

  it('a refusal on that click shows the message, keeps the button and focus on it, and the next click adds', async () => {
    const user = userEvent.setup()
    await addThroughDialog(user, true)
    const button = await screen.findByRole('button', { name: 'Verified, add the passkey' })
    await waitFor(() => expect(document.activeElement).toBe(button))
    // A real browser takes focus off a button once it is disabled; jsdom does not,
    // so blur here or the focus check below would pass without the refocus.
    button.blur()
    create.mockRejectedValueOnce(new DOMException('', 'NotAllowedError'))

    fireEvent.click(button)
    expect((await screen.findByRole('alert')).textContent).toBe("The browser didn't create the passkey. Try again.")
    const again = screen.getByRole('button', { name: 'Verified, add the passkey' })
    await waitFor(() => expect(document.activeElement).toBe(again))

    fireEvent.click(again)
    expect(create).toHaveBeenCalledTimes(2)
    expect(startCount()).toBe(3)
    await waitFor(() => expect(finishUrls()).toHaveLength(1))
  })

  it('a dialog that is cancelled creates nothing, opens no panel and leaves the add button usable', async () => {
    const user = userEvent.setup()
    await addThroughDialog(user, false)
    await flush()
    expect(screen.getByRole('button', { name: 'Add a passkey' }).hasAttribute('disabled')).toBe(false)
    expect(create).not.toHaveBeenCalled()
    expect(startCount()).toBe(2)
    expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull()
    expect(screen.queryByRole('group', { name: 'Verify your second factor' })).toBeNull()
  })
})

describe('adding a passkey without a step-up (#632)', () => {
  it('still starts inside the click, and a finished add ends in the list', async () => {
    const user = userEvent.setup()
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    await user.type(screen.getByLabelText('Name this key'), 'Work laptop')
    await user.click(screen.getByRole('button', { name: 'Add a passkey' }))

    await waitFor(() => expect(create).toHaveBeenCalledTimes(1))
    expect(startCount()).toBe(1)
    expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull()
    await waitFor(() => expect(finishUrls()).toEqual(['/me/passkeys/register/finish?name=Work%20laptop']))
  })

  it('a dismissed prompt there shows nothing and opens no panel', async () => {
    const user = userEvent.setup()
    create.mockRejectedValueOnce(new DOMException('', 'NotAllowedError'))
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    await user.click(screen.getByRole('button', { name: 'Add a passkey' }))

    await waitFor(() => expect(create).toHaveBeenCalledTimes(1))
    await flush()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Verified, add the passkey' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Prepare again' })).toBeNull()
  })
})
