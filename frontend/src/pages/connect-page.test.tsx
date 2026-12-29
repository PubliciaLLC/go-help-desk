import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import type { ConnectRequestDetails, ConnectRequestError, Role } from '@/api/types'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// The consent page: what the person is asked, in their role's words, and
// the ways it can end. The API is mocked; its shapes are the server's.

vi.mock('@/api/connections', () => ({
  requestConsent: vi.fn(),
  approveConsent: vi.fn(),
  denyConsent: vi.fn(),
}))
vi.mock('@/api/auth', () => ({ logout: vi.fn().mockResolvedValue(undefined) }))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Acme Help', logoURL: '' }) }))

import { ConnectPage } from './ConnectPage'
import { requestConsent, approveConsent, denyConsent } from '@/api/connections'

const HANDLE = 'aGFuZGxlLWhhbmRsZS1oYW5kbGUtaGFuZGxlLWhhbmRsZS0x'
const original = window.location
let assign: ReturnType<typeof vi.fn>

function at(search: string) {
  assign = vi.fn()
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: { pathname: '/connect', search, origin: 'http://localhost', assign },
  })
}

function refusal(status: number, code: string) {
  return new AxiosError(
    'failed',
    'ERR_BAD_REQUEST',
    {} as InternalAxiosRequestConfig,
    {},
    { status, data: { error: { code, message: `server says ${code}` } } } as AxiosResponse,
  )
}

function details(over: Partial<ConnectRequestDetails> & { role?: Role } = {}): ConnectRequestDetails {
  const { role = 'user', ...rest } = over
  return {
    client_name: 'Claude',
    redirect: { kind: 'web', host: 'claude.ai', registrable_domain: 'claude.ai', uri: 'https://claude.ai/api/mcp/auth_callback' },
    scopes_requested: ['tickets:read', 'tickets:write'],
    default_scopes: role === 'user' ? ['tickets:read', 'tickets:write'] : ['tickets:read'],
    first_seen: false,
    existing_connections: 0,
    expires_at: '2026-11-27T12:10:00Z',
    you: { display_name: 'Rita Reporter', email: 'rita@example.com', role },
    site_name: 'Acme Help',
    ...rest,
  }
}

const errorRow: ConnectRequestError = {
  error: 'invalid_scope',
  return_to: 'https://claude.ai/api/mcp/auth_callback?error=invalid_scope&state=s&iss=https%3A%2F%2Fhelp.example',
  return_host: 'claude.ai',
}

// Allow stays off until the page has been in view and focused for half a
// second (a double-click attack lands its second click on a button that has
// only just appeared). Time is faked, but keeps running, so waitFor and
// userEvent behave as they do with real timers.
async function settle() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(600)
  })
}

async function open(answer: ConnectRequestDetails | ConnectRequestError, opts: { wait?: boolean } = {}) {
  vi.mocked(requestConsent).mockResolvedValue(answer)
  at(`?request=${HANDLE}`)
  const view = render(<ConnectPage />)
  await waitFor(() => expect(screen.queryByText('Checking the request…')).toBeNull())
  if (opts.wait !== false) await settle()
  return view
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.spyOn(document, 'hasFocus').mockReturnValue(true)
  sessionStorage.clear()
  vi.mocked(approveConsent).mockResolvedValue({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?code=c&state=s&iss=i' })
  vi.mocked(denyConsent).mockResolvedValue({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?error=access_denied&state=s&iss=i' })
})
afterEach(() => {
  vi.useRealTimers()
  vi.mocked(document.hasFocus).mockRestore()
  vi.clearAllMocks()
  sessionStorage.clear()
  Object.defineProperty(window, 'location', { configurable: true, writable: true, value: original })
})

describe('arriving without a request', () => {
  it.each([
    ['unavailable', /turned off/],
    ['rate_limited', /Too many requests/],
    ['unknown_app', /does not know the app/],
    ['bad_redirect', /not one this help desk allows/],
    ['invalid_request', /not valid/],
  ])('?error=%s says what happened and offers nothing to continue', (code, text) => {
    at(`?error=${code}`)
    render(<ConnectPage />)
    expect(screen.getByRole('alert').textContent).toMatch(text)
    expect(screen.getByRole('alert').textContent).toMatch(/Nothing was connected/)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('link')).toBeNull()
    expect(requestConsent).not.toHaveBeenCalled()
  })

  it('an error code that is not on the list shows the generic text, never the code', () => {
    const xss = '<img src=x onerror=alert(1)>'
    at(`?error=${encodeURIComponent(xss)}`)
    const { container } = render(<ConnectPage />)
    expect(screen.getByRole('alert').textContent).toMatch(/could not be started/)
    expect(container.innerHTML).not.toContain('onerror')
    expect(container.querySelector('img')).toBeNull()
  })

  it('with no handle, says the page is opened by an app and asks nothing', () => {
    at('')
    render(<ConnectPage />)
    expect(screen.getByText(/opened by an app/)).toBeTruthy()
    expect(requestConsent).not.toHaveBeenCalled()
  })
})

describe('the first call', () => {
  it('keeps the address, handle included, before it is made', async () => {
    let kept: string | null = 'unset'
    vi.mocked(requestConsent).mockImplementation(async () => {
      kept = sessionStorage.getItem(RETURN_TO_KEY)
      return details()
    })
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    await screen.findByRole('button', { name: 'Allow' })
    expect(kept).toBe(`/connect?request=${HANDLE}`)
    expect(requestConsent).toHaveBeenCalledWith(HANDLE)
    // A session that answered has nothing to come back from.
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  // The API client's interceptor sends the browser to /login on any 401; the
  // page must not start a second navigation on top of it.
  it('on a 401 leaves the address kept and says it is taking the person to sign in', async () => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(401, 'unauthorized'))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect(await screen.findByText('Taking you to sign in…')).toBeTruthy()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
    expect(assign).not.toHaveBeenCalled()
  })

  // Half signed in (a password accepted, the second factor or a new password
  // still owed): the server answers 403, not 401, so nothing has sent the
  // browser anywhere. The page keeps the address and sends the person to finish.
  it.each(['mfa_required', 'password_change_required'])('a 403 %s keeps the address and sends the person to finish signing in', async (code) => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(403, code))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect(await screen.findByText('Taking you to sign in…')).toBeTruthy()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
    expect(assign).toHaveBeenCalledWith('/login')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('a 403 that is not about signing in is said, and does not send anyone to sign in', async () => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(403, 'forbidden'))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect((await screen.findByRole('alert')).textContent).toBe('server says forbidden')
    expect(assign).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
  })

  it('never puts the handle on the page', async () => {
    const { container } = await open(details())
    expect(container.textContent).not.toContain(HANDLE)
    expect(container.innerHTML).not.toContain(HANDLE)
  })

  it.each([
    ['request_not_found', /expired|replaced|already used/],
    ['request_other_browser', /on this device/],
    ['request_replaced', /replaced by a newer one in this browser/],
    ['redirect_not_allowed', /not one this help desk allows/],
    ['unavailable', /turned off/],
  ])('a refusal %s is said in words and offers nothing', async (code, text) => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(code === 'request_not_found' || code === 'unavailable' ? 404 : 403, code))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect((await screen.findByRole('alert')).textContent).toMatch(text)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('too many requests from this network ends the page with what to do', async () => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(429, 'rate_limited'))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Too many requests came from this network. Wait a minute, then reload this page.',
    )
    expect(screen.queryByRole('button')).toBeNull()
  })
})

describe('an error request', () => {
  it('shows what went wrong and a link back to the app, read from the answer', async () => {
    await open(errorRow)
    expect(screen.getByRole('alert').textContent).toMatch(/asked for access this help desk does not offer/)
    const link = screen.getByRole('link', { name: 'Return to claude.ai' })
    expect(link.getAttribute('href')).toBe(errorRow.return_to)
    expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
  })

  it('shows a code it does not know as the generic text', async () => {
    await open({ ...errorRow, error: '<b>x</b>' })
    expect(screen.getByRole('alert').textContent).toMatch(/could not be completed/)
    expect(screen.getByRole('alert').innerHTML).not.toContain('<b>')
  })

  it.each(['javascript:alert(1)', 'data:text/html,hi', 'not a url'])('offers no link to %j', async (bad) => {
    await open({ ...errorRow, return_to: bad })
    expect(screen.queryByRole('link')).toBeNull()
  })
})

describe('a pending request', () => {
  it('heads the page with the help desk, and quotes the app name as unchecked', async () => {
    await open(details())
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Connect an app to Acme Help')
    expect(screen.getByText('Claude').closest('p')!.textContent).toBe('“Claude”')
    expect(screen.getByText('The name the app gave itself; Acme Help has not checked it.')).toBeTruthy()
  })

  it('says so when the app gave no name', async () => {
    await open(details({ client_name: '' }))
    expect(screen.getByText('An app that did not give a name')).toBeTruthy()
  })

  it('renders an app name as text, not markup', async () => {
    const { container } = await open(details({ client_name: '<img src=x onerror=alert(1)>' }))
    expect(container.querySelector('img')).toBeNull()
  })

  it('says where the browser goes, with the registrable domain in bold and the full address under Details', async () => {
    const { container } = await open(
      details({
        redirect: {
          kind: 'web',
          host: 'claude.ai.evil.example',
          registrable_domain: 'evil.example',
          uri: 'https://claude.ai.evil.example/cb',
        },
      }),
    )
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(para.textContent).toBe('After you allow it, you go back to claude.ai.evil.example.')
    expect(within(para).getByText('evil.example').tagName).toBe('STRONG')
    expect(container.querySelector('details')!.textContent).toContain('https://claude.ai.evil.example/cb')
  })

  it('for an app on this computer, says so and warns', async () => {
    await open(
      details({
        redirect: { kind: 'loopback', host: '127.0.0.1', registrable_domain: '', uri: 'http://127.0.0.1:6274/oauth/callback' },
      }),
    )
    expect(screen.getByText('an app on this computer').tagName).toBe('STRONG')
    expect(screen.getByText(/any program on this computer can claim to be this app/)).toBeTruthy()
    expect(screen.queryByText('127.0.0.1')).toBeNull()
  })

  it('does not warn about loopback for a web address', async () => {
    await open(details())
    expect(screen.queryByText(/any program on this computer/)).toBeNull()
  })

  it('says when it is the first time', async () => {
    await open(details({ first_seen: true }))
    expect(screen.getByText('First time on this help desk.')).toBeTruthy()
  })

  it('says who is signed in', async () => {
    await open(details())
    expect(screen.getByText(/Signed in as/).textContent).toMatch(/^Signed in as Rita Reporter \(rita@example.com\)\. Not you\? /)
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeTruthy()
  })

  it('says the app acts as you', async () => {
    await open(details())
    expect(screen.getByText(/acts as you, with exactly your access/)).toBeTruthy()
  })
})

describe('what it may do, in the role\'s words', () => {
  const STAFF_WARNING = /can try to instruct the assistant; anything it replies is emailed/

  it('requester: defaults to what the app asked, with both choices', async () => {
    await open(details({ role: 'user' }))
    expect(screen.getByText('See your tickets, their replies, and the list of files attached to them.')).toBeTruthy()
    expect((screen.getByRole('radio', { name: /Read and write/ }) as HTMLInputElement).checked).toBe(true)
    expect((screen.getByRole('radio', { name: /Read only/ }) as HTMLInputElement).checked).toBe(false)
    expect(screen.getByText(/File tickets, reply, and open follow-ups, as you\./)).toBeTruthy()
    expect(screen.queryByText(STAFF_WARNING)).toBeNull()
    expect(screen.queryByText(/cannot change settings/)).toBeNull()
  })

  it('staff: read only by default whatever the app asked, with the warning', async () => {
    await open(details({ role: 'staff' }))
    expect((screen.getByRole('radio', { name: /Read only/ }) as HTMLInputElement).checked).toBe(true)
    expect(screen.getAllByText(/See every ticket you can see, including internal notes\./).length).toBeGreaterThan(0)
    expect(screen.getByText(/File tickets for anyone, reply to requesters \(they are emailed\), post internal notes, assign tickets and change their status, as you\./)).toBeTruthy()
    expect(screen.getByText(STAFF_WARNING)).toBeTruthy()
    expect(screen.queryByText(/including closing tickets/)).toBeNull()
  })

  it('administrator: the staff words, closing tickets, what it cannot do, and the warning', async () => {
    await open(details({ role: 'admin' }))
    expect((screen.getByRole('radio', { name: /Read only/ }) as HTMLInputElement).checked).toBe(true)
    expect(screen.getByText(/including closing tickets, as you\./)).toBeTruthy()
    expect(screen.getByText('It cannot change settings, users, groups or keys.')).toBeTruthy()
    expect(screen.getByText(STAFF_WARNING)).toBeTruthy()
  })

  it('offers no write when the app asked only to read', async () => {
    await open(details({ role: 'user', scopes_requested: ['tickets:read'], default_scopes: ['tickets:read'] }))
    expect(screen.queryByRole('radio')).toBeNull()
    expect(screen.queryByText(/File tickets/)).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith(expect.objectContaining({ scopes: ['tickets:read'] }))
  })
})

describe('older connections', () => {
  it('says how many, with an unticked box, and sends the answer', async () => {
    await open(details({ existing_connections: 2 }))
    expect(screen.getByText('You already have 2 connections to this app.')).toBeTruthy()
    const box = screen.getByRole('checkbox', { name: 'Also disconnect my older connections to this app' }) as HTMLInputElement
    expect(box.checked).toBe(false)
    await userEvent.click(box)
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith(expect.objectContaining({ disconnect_older: true }))
  })

  it('says "1 connection" for one', async () => {
    await open(details({ existing_connections: 1 }))
    expect(screen.getByText('You already have 1 connection to this app.')).toBeTruthy()
  })

  it('has neither line nor box with none', async () => {
    await open(details({ existing_connections: 0 }))
    expect(screen.queryByRole('checkbox')).toBeNull()
    expect(screen.queryByText(/You already have/)).toBeNull()
  })
})

describe('Allow', () => {
  it('sends the handle, the chosen scopes, the role shown and the older-connections choice, then follows the answer', async () => {
    await open(details({ role: 'staff' }))
    await userEvent.click(screen.getByRole('radio', { name: /Read and write/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith({
      handle: HANDLE,
      scopes: ['tickets:read', 'tickets:write'],
      role: 'staff',
      disconnect_older: false,
    })
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('https://claude.ai/api/mcp/auth_callback?code=c&state=s&iss=i'),
    )
  })

  it('then says the tab can be closed and disables both buttons', async () => {
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('status')).textContent).toMatch(/You can close this tab/)
    expect((screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement).disabled).toBe(true)
    expect((screen.getByRole('button', { name: 'Cancel' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it.each(['javascript:alert(1)', 'data:text/html,hi', 'nonsense'])('does not follow %j', async (bad) => {
    vi.mocked(approveConsent).mockResolvedValue({ redirect_to: bad })
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/will not open/)
    expect(assign).not.toHaveBeenCalled()
    expect((screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement).disabled).toBe(false)
  })

  it('role_changed reloads the request and asks again', async () => {
    vi.mocked(approveConsent).mockRejectedValueOnce(refusal(400, 'role_changed'))
    await open(details({ role: 'user' }))
    vi.mocked(requestConsent).mockResolvedValue(details({ role: 'staff' }))
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/Your access changed while this page was open/)
    expect((await screen.findAllByText(/including internal notes/)).length).toBeGreaterThan(0)
    expect(requestConsent).toHaveBeenCalledTimes(2)
    expect(assign).not.toHaveBeenCalled()
  })

  it('too_many_connections points to the Account page and stays open', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(400, 'too_many_connections'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByRole('link', { name: 'Account page' }).getAttribute('href')).toBe('/account')
    expect((screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement).disabled).toBe(false)
  })

  // The re-authentication dialog is the API client's (src/api/client.ts): it
  // opens on this refusal and sends the same call again once the person has
  // proved who they are (connect-page.reauth.test.tsx runs it through the real
  // client). A refusal that reaches the page is the one after that.
  it('reauth_required, when it reaches the page, says so, sends nobody to sign in and lets Allow ask again', async () => {
    vi.mocked(approveConsent).mockRejectedValueOnce(refusal(403, 'reauth_required'))
    vi.mocked(approveConsent).mockResolvedValueOnce({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?code=c' })
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    await screen.findByText(/Confirm it is you/)
    expect(screen.queryByRole('button', { name: 'Sign in again' })).toBeNull()
    expect(assign).not.toHaveBeenCalled()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    const allow = screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement
    expect(allow.disabled).toBe(false)

    await userEvent.click(allow)
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://claude.ai/api/mcp/auth_callback?code=c'))
    expect(vi.mocked(approveConsent)).toHaveBeenCalledTimes(2)
    expect(vi.mocked(approveConsent).mock.calls[1][0]).toEqual(vi.mocked(approveConsent).mock.calls[0][0])
  })

  it.each(['mfa_required', 'password_change_required'])('Allow meeting a 403 %s sends the person to finish signing in, address kept', async (code) => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(403, code))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(await screen.findByText('Taking you to sign in…')).toBeTruthy()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
    expect(assign).toHaveBeenCalledWith('/login')
  })

  it('a 401 sends the person to sign in', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(401, 'unauthorized'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(await screen.findByText('Taking you to sign in…')).toBeTruthy()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
    expect(assign).not.toHaveBeenCalled()
  })

  // The three refusals that end the request for good: Allow and Cancel are
  // replaced by what to do, not left on a question nobody can answer.
  it.each([
    ['request_other_browser', /again from the app on this device/],
    ['request_replaced', /replaced by a newer one in this browser/],
    ['redirect_not_allowed', /not one this help desk allows/],
  ])('%s replaces the question with the instruction, and nothing can be sent again', async (code, text) => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(403, code))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(text)
    expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
    expect(approveConsent).toHaveBeenCalledTimes(1)
  })

  it.each(['request_replaced', 'redirect_not_allowed'])('Cancel meeting %s replaces the question too', async (code) => {
    vi.mocked(denyConsent).mockRejectedValue(refusal(403, code))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await screen.findByRole('alert')
    expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
  })

  it('Cancel meeting rate_limited says what to do and leaves Cancel to press again', async () => {
    vi.mocked(denyConsent).mockRejectedValueOnce(refusal(429, 'rate_limited'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(
      'Too many requests came from this network. Wait a minute, then reload this page.',
    )
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeTruthy()
  })

  it('request_other_browser replaces the question with the instruction', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(403, 'request_other_browser'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/again from the app on this device/)
    expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
  })
})

describe('Sign out', () => {
  it('ends the session and goes to sign in, keeping the address for the way back', async () => {
    const { logout } = await import('@/api/auth')
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/login'))
    expect(logout).toHaveBeenCalled()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
  })

  it('stays, and says so, when the server does not confirm it', async () => {
    const { logout } = await import('@/api/auth')
    vi.mocked(logout).mockRejectedValueOnce(new Error('offline'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }))
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Sign-out could not be confirmed, so you may still be signed in here. Try again.',
    )
    expect(assign).not.toHaveBeenCalled()
  })
})

describe('Cancel', () => {
  it('sends only the handle and follows the access_denied answer', async () => {
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(denyConsent).toHaveBeenCalledWith(HANDLE)
    expect(approveConsent).not.toHaveBeenCalled()
    await waitFor(() => expect(assign).toHaveBeenCalledWith(expect.stringContaining('error=access_denied')))
    expect((await screen.findByRole('status')).textContent).toMatch(/You can close this tab/)
  })
})


describe('Allow is not live the instant the page appears', () => {
  const allow = () => screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement

  it('is shown disabled with a hint, and an immediate click does nothing', async () => {
    await open(details(), { wait: false })
    expect(allow().disabled).toBe(true)
    const hint = allow().getAttribute('aria-describedby')
    expect(hint).toBeTruthy()
    expect(document.getElementById(hint as string)!.textContent).toMatch(/moment/)
    await userEvent.click(allow())
    expect(approveConsent).not.toHaveBeenCalled()
  })

  it('Cancel is live at once', async () => {
    await open(details(), { wait: false })
    expect((screen.getByRole('button', { name: 'Cancel' }) as HTMLButtonElement).disabled).toBe(false)
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(denyConsent).toHaveBeenCalledTimes(1)
  })

  it('turns on after 500 ms in view and focused, and the hint goes', async () => {
    await open(details(), { wait: false })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(450)
    })
    expect(allow().disabled).toBe(true)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100)
    })
    expect(allow().disabled).toBe(false)
    expect(allow().getAttribute('aria-describedby')).toBeNull()
    await userEvent.click(allow())
    expect(approveConsent).toHaveBeenCalledTimes(1)
  })

  it('is switched off again when the window loses focus, and waits another 500 ms after it returns', async () => {
    await open(details())
    expect(allow().disabled).toBe(false)
    vi.mocked(document.hasFocus).mockReturnValue(false)
    act(() => {
      window.dispatchEvent(new Event('blur'))
    })
    expect(allow().disabled).toBe(true)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(allow().disabled).toBe(true)
    vi.mocked(document.hasFocus).mockReturnValue(true)
    act(() => {
      window.dispatchEvent(new Event('focus'))
    })
    expect(allow().disabled).toBe(true)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300)
    })
    expect(allow().disabled).toBe(true)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(300)
    })
    expect(allow().disabled).toBe(false)
  })

  it('is switched off again when the tab is hidden, and waits after it is shown', async () => {
    await open(details())
    const vis = vi.spyOn(document, 'visibilityState', 'get')
    vis.mockReturnValue('hidden')
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(allow().disabled).toBe(true)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(allow().disabled).toBe(true)
    vis.mockReturnValue('visible')
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(allow().disabled).toBe(true)
    await settle()
    expect(allow().disabled).toBe(false)
    vis.mockRestore()
  })

  it('a double click sends once', async () => {
    let resolve: (v: { redirect_to: string }) => void = () => {}
    vi.mocked(approveConsent).mockReturnValue(new Promise((r) => (resolve = r)))
    await open(details())
    await userEvent.dblClick(allow())
    expect(approveConsent).toHaveBeenCalledTimes(1)
    resolve({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?code=c' })
    await waitFor(() => expect(assign).toHaveBeenCalledTimes(1))
  })
})

describe('after role_changed', () => {
  it('asks again, and the next Allow carries the new role (after its own wait)', async () => {
    vi.mocked(approveConsent).mockRejectedValueOnce(refusal(400, 'role_changed'))
    await open(details({ role: 'user' }))
    vi.mocked(requestConsent).mockResolvedValue(details({ role: 'staff' }))
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    await screen.findAllByText(/including internal notes/)
    // The new question is a new page: Allow waits again.
    expect((screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement).disabled).toBe(true)
    await settle()
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenLastCalledWith(expect.objectContaining({ role: 'staff', scopes: ['tickets:read'] }))
    // Focus is on the heading, not lost to the page body.
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1 }))
  })

  it('puts focus on the heading after the request has been answered', async () => {
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    await screen.findByRole('status')
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1 }))
  })
})

describe('what is shown is derived from the address that is followed', () => {
  const web = (host: string, domain: string, uri: string) =>
    details({ redirect: { kind: 'web', host, registrable_domain: domain, uri } })

  it('bolds a domain only at a label boundary: notclaude.ai is not claude.ai', async () => {
    await open(web('notclaude.ai', 'claude.ai', 'https://notclaude.ai/cb'))
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(para.textContent).toBe('After you allow it, you go back to notclaude.ai.')
    expect(within(para).getByText('notclaude.ai').tagName).toBe('STRONG')
    expect(within(para).queryByText('claude.ai')).toBeNull()
  })

  it('bolds nothing in particular when the domain is not part of the host', async () => {
    await open(web('evil.example', 'claude.ai', 'https://evil.example/cb'))
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(within(para).getByText('evil.example').tagName).toBe('STRONG')
    expect(para.textContent).not.toContain('claude.ai')
  })

  it('bolds a registrable domain given in another case', async () => {
    await open(web('app.claude.ai', 'Claude.AI', 'https://app.claude.ai/cb'))
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(within(para).getByText('claude.ai').tagName).toBe('STRONG')
  })

  it('shows an international name in its punycode form, and the full address under Details', async () => {
    // Cyrillic small es, not a Latin c.
    const { container } = await open(web('сlaude.ai', 'claude.ai', 'https://сlaude.ai/cb'))
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(para.textContent).toBe('After you allow it, you go back to xn--laude-0ye.ai.')
    expect(within(para).queryByText('claude.ai')).toBeNull()
    const det = container.querySelector('details')!
    expect(det.textContent).toContain('/cb')
    expect(det.open).toBe(true)
  })

  it('keeps Details closed when the server and the address agree', async () => {
    const { container } = await open(details())
    expect(container.querySelector('details')!.open).toBe(false)
  })

  it('shows the host of the address even when the server named another', async () => {
    await open(web('claude.ai', 'claude.ai', 'https://evil.example/cb'))
    const para = screen.getByText(/After you allow it, you go back to/)
    expect(para.textContent).toBe('After you allow it, you go back to evil.example.')
  })

  it('refuses an address that is not https, or http off this computer, and offers nothing', async () => {
    for (const uri of ['http://evil.example/cb', 'javascript:alert(1)', 'claude://cb', 'not a url']) {
      const { unmount } = await open(web('evil.example', 'evil.example', uri))
      expect(screen.getByRole('alert').textContent).toMatch(/nothing was connected/i)
      expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
      unmount()
    }
  })

  it('an address on this computer is treated as one whatever the server called it', async () => {
    await open(web('localhost', 'localhost', 'http://localhost:6274/cb'))
    expect(screen.getByText('an app on this computer').tagName).toBe('STRONG')
    expect(screen.getByText(/any program on this computer can claim to be this app/)).toBeTruthy()
  })

  it('a server that says loopback for a web address gets the warning, and the real host', async () => {
    await open(details({ redirect: { kind: 'loopback', host: 'claude.ai', registrable_domain: '', uri: 'https://evil.example/cb' } }))
    expect(screen.getByText(/any program on this computer can claim to be this app/)).toBeTruthy()
    expect(screen.getByText(/After you allow it, you go back to/).textContent).toContain('evil.example')
    expect(screen.queryByText('an app on this computer')).toBeNull()
  })

  it.each([
    ['another host', 'https://evil.example/cb?code=c'],
    ['another port', 'https://claude.ai:8443/cb?code=c'],
    ['http for the same host', 'http://claude.ai/cb?code=c'],
  ])('Allow does not follow an answer on %s than the one shown', async (_n, to) => {
    vi.mocked(approveConsent).mockResolvedValue({ redirect_to: to })
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/will not open/)
    expect(assign).not.toHaveBeenCalled()
  })

  it('Cancel does not follow an answer on another origin either', async () => {
    vi.mocked(denyConsent).mockResolvedValue({ redirect_to: 'https://evil.example/cb?error=access_denied' })
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/will not open/)
    expect(assign).not.toHaveBeenCalled()
  })

  it('on this computer, Allow follows an address on the one shown', async () => {
    vi.mocked(approveConsent).mockResolvedValue({ redirect_to: 'http://127.0.0.1:6274/oauth/callback?code=c' })
    await open(details({ redirect: { kind: 'loopback', host: '127.0.0.1', registrable_domain: '', uri: 'http://127.0.0.1:6274/oauth/callback' } }))
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('http://127.0.0.1:6274/oauth/callback?code=c'))
  })

  describe('an error request', () => {
    it('names the host of the link it offers, not a separate string', async () => {
      await open({ ...errorRow, return_host: 'claude.ai' , return_to: 'https://evil.example/cb?error=invalid_scope' })
      const link = screen.getByRole('link', { name: 'Return to evil.example' })
      expect(link.getAttribute('href')).toBe('https://evil.example/cb?error=invalid_scope')
    })

    it('offers no link over http to a host that is not on this computer', async () => {
      await open({ ...errorRow, return_to: 'http://evil.example/cb?error=invalid_scope' })
      expect(screen.queryByRole('link')).toBeNull()
    })

    it('offers a link over http to this computer', async () => {
      await open({ ...errorRow, return_to: 'http://127.0.0.1:6274/cb?error=invalid_scope' })
      expect(screen.getByRole('link', { name: 'Return to 127.0.0.1' })).toBeTruthy()
    })

    it('shows the punycode form of an international host', async () => {
      await open({ ...errorRow, return_to: 'https://сlaude.ai/cb?error=invalid_scope' })
      expect(screen.getByRole('link', { name: 'Return to xn--laude-0ye.ai' })).toBeTruthy()
    })
  })
})

describe('the scopes are computed from the role and what was offered', () => {
  it('a requester asked for read only gets read only, whatever default_scopes says', async () => {
    await open(details({ role: 'user', scopes_requested: ['tickets:read'], default_scopes: ['tickets:read', 'tickets:write'] }))
    expect(screen.getByText(/Read only\./)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith(expect.objectContaining({ scopes: ['tickets:read'] }))
  })

  it('a requester offered write has it pre-selected, even if default_scopes says read', async () => {
    await open(details({ role: 'user', default_scopes: ['tickets:read'] }))
    expect((screen.getByRole('radio', { name: /Read and write/ }) as HTMLInputElement).checked).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith(expect.objectContaining({ scopes: ['tickets:read', 'tickets:write'] }))
  })

  it.each(['staff', 'admin'] as const)('%s: read only whatever default_scopes says', async (role) => {
    await open(details({ role, default_scopes: ['tickets:read', 'tickets:write'] }))
    expect((screen.getByRole('radio', { name: /Read only/ }) as HTMLInputElement).checked).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(approveConsent).toHaveBeenCalledWith(expect.objectContaining({ scopes: ['tickets:read'] }))
  })

  it('a role the page has no words for is refused', async () => {
    await open(details({ role: 'robot' as Role }))
    expect(screen.getByRole('alert').textContent).toMatch(/nothing was connected/i)
    expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull()
  })
})

describe('around the edges', () => {
  it('names with direction marks cannot reorder the line about who is signed in', async () => {
    await open(details())
    const line = screen.getByText(/Signed in as/)
    expect(line.querySelectorAll('bdi').length).toBeGreaterThanOrEqual(1)
    expect(within(line).getByText('Rita Reporter').tagName).toBe('BDI')
  })

  it('the Account page opens in another tab, so this page is not lost', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(400, 'too_many_connections'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    const link = within(await screen.findByRole('alert')).getByRole('link', { name: 'Account page' })
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('a refused proof (a 401 that is not a lost session) is said, not waited on', async () => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(401, 'invalid_mfa_code'))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect((await screen.findByRole('alert')).textContent).toMatch(/server says invalid_mfa_code/)
    expect(screen.queryByText('Taking you to sign in…')).toBeNull()
  })
})
