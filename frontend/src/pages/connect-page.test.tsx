import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import type { ConnectRequestDetails, ConnectRequestError, Role } from '@/api/types'
import { RETURN_TO_KEY } from '@/lib/returnTo'

// The consent page (H6): what the person is asked, in their role's words, and
// the ways it can end. The API is mocked; its shapes are the contract's.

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

async function open(answer: ConnectRequestDetails | ConnectRequestError) {
  vi.mocked(requestConsent).mockResolvedValue(answer)
  at(`?request=${HANDLE}`)
  const view = render(<ConnectPage />)
  await waitFor(() => expect(screen.queryByText('Checking the request…')).toBeNull())
  return view
}

beforeEach(() => {
  sessionStorage.clear()
  vi.mocked(approveConsent).mockResolvedValue({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?code=c&state=s&iss=i' })
  vi.mocked(denyConsent).mockResolvedValue({ redirect_to: 'https://claude.ai/api/mcp/auth_callback?error=access_denied&state=s&iss=i' })
})
afterEach(() => {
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

  it('never puts the handle on the page', async () => {
    const { container } = await open(details())
    expect(container.textContent).not.toContain(HANDLE)
    expect(container.innerHTML).not.toContain(HANDLE)
  })

  it.each([
    ['request_not_found', /expired|replaced|already used/],
    ['request_other_browser', /on this device/],
    ['unavailable', /turned off/],
  ])('a refusal %s is said in words and offers nothing', async (code, text) => {
    vi.mocked(requestConsent).mockRejectedValue(refusal(code === 'request_other_browser' ? 403 : 404, code))
    at(`?request=${HANDLE}`)
    render(<ConnectPage />)
    expect((await screen.findByRole('alert')).textContent).toMatch(text)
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
    expect(screen.getByText(/Signed in as Rita Reporter \(rita@example.com\)\. Not you\?/)).toBeTruthy()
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

  it('reauth_required offers to sign in again, and keeps the address for the way back', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(403, 'reauth_required'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    await screen.findByText(/Confirm it is you/)
    await userEvent.click(screen.getByRole('button', { name: 'Sign in again' }))
    expect(assign).toHaveBeenCalledWith('/login')
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
  })

  it('a 401 sends the person to sign in', async () => {
    vi.mocked(approveConsent).mockRejectedValue(refusal(401, 'unauthorized'))
    await open(details())
    await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
    expect(await screen.findByText('Taking you to sign in…')).toBeTruthy()
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBe(`/connect?request=${HANDLE}`)
    expect(assign).not.toHaveBeenCalled()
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
