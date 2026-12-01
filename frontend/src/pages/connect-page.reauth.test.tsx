import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import type { ConnectRequestDetails } from '@/api/types'
import { api } from '@/api/client'
import { reauth } from '@/lib/reauth'

// The consent page through the real API client (H6, H1/H2). Approving asks for a
// fresh proof (403 reauth_required on a stale session): the client opens the
// re-authentication dialog and, once the person has proved who they are, sends
// the refused call again, so the page never sees the refusal. The page's own
// test (connect-page.test.tsx) mocks the client; this one does not.

vi.mock('@/api/auth', () => ({ logout: vi.fn().mockResolvedValue(undefined) }))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Acme Help', logoURL: '' }) }))

import { ConnectPage } from './ConnectPage'

const HANDLE = 'aGFuZGxlLWhhbmRsZS1oYW5kbGUtaGFuZGxlLWhhbmRsZS0x'
const CALLBACK = 'https://claude.ai/api/mcp/auth_callback?code=c&state=s&iss=i'
const original = window.location
const originalAdapter = api.defaults.adapter

let calls: InternalAxiosRequestConfig[]
let assign: ReturnType<typeof vi.fn>

const details: ConnectRequestDetails = {
  client_name: 'Claude',
  redirect: { kind: 'web', host: 'claude.ai', registrable_domain: 'claude.ai', uri: 'https://claude.ai/api/mcp/auth_callback' },
  scopes_requested: ['tickets:read', 'tickets:write'],
  default_scopes: ['tickets:read', 'tickets:write'],
  first_seen: false,
  existing_connections: 0,
  expires_at: '2026-11-27T12:10:00Z',
  you: { display_name: 'Rita Reporter', email: 'rita@example.com', role: 'user' },
  site_name: 'Acme Help',
}

// serve answers the page's two calls: the request, always, and the approval by
// the handler it is given (its call number counts approvals only).
function serve(approve: (n: number) => { status: number; data: unknown }) {
  let approvals = 0
  api.defaults.adapter = async (config) => {
    calls.push(config)
    const answer = config.url === '/connect/request' ? { status: 200, data: details } : approve(++approvals)
    const response = { data: answer.data, status: answer.status, statusText: '', headers: {}, config }
    if (answer.status >= 400) throw new AxiosError('failed', String(answer.status), config, null, response as never)
    return response as never
  }
}

const refused = { status: 403, data: { error: { code: 'reauth_required', message: "Confirm it's you to continue." } } }
const approvals = () => calls.filter((c) => c.url === '/connect/approve')

async function openAndAllow() {
  assign = vi.fn()
  Object.defineProperty(window, 'location', {
    configurable: true,
    writable: true,
    value: { pathname: '/connect', search: `?request=${HANDLE}`, origin: 'http://localhost', assign },
  })
  render(<ConnectPage />)
  await screen.findByRole('button', { name: 'Allow' })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(600) // Allow waits for the page to have been in view
  })
  await userEvent.click(screen.getByRole('button', { name: 'Allow' }))
}

beforeEach(() => {
  calls = []
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.spyOn(document, 'hasFocus').mockReturnValue(true)
  sessionStorage.clear()
})
afterEach(() => {
  if (reauth.isOpen()) reauth.settle(false)
  api.defaults.adapter = originalAdapter
  vi.useRealTimers()
  vi.mocked(document.hasFocus).mockRestore()
  sessionStorage.clear()
  Object.defineProperty(window, 'location', { configurable: true, writable: true, value: original })
})

describe('approving with a stale proof', () => {
  it('opens the dialog, and once the person has proved it sends the same approval again and follows it', async () => {
    serve((n) => (n === 1 ? refused : { status: 200, data: { redirect_to: CALLBACK } }))
    await openAndAllow()

    await waitFor(() => expect(reauth.isOpen()).toBe(true))
    expect(approvals()).toHaveLength(1)
    expect(assign).not.toHaveBeenCalled()
    expect(screen.queryByText(/Confirm it is you/)).toBeNull()

    act(() => reauth.settle(true))
    await waitFor(() => expect(assign).toHaveBeenCalledWith(CALLBACK))
    expect(approvals()).toHaveLength(2)
    expect(JSON.parse(approvals()[1].data as string)).toEqual(JSON.parse(approvals()[0].data as string))
    expect(JSON.parse(approvals()[0].data as string)).toEqual({
      handle: HANDLE, scopes: ['tickets:read', 'tickets:write'], role: 'user', disconnect_older: false,
    })
  })

  it('when the person closes the dialog, says so, connects nothing and leaves Allow to try again', async () => {
    serve((n) => (n === 1 ? refused : { status: 200, data: { redirect_to: CALLBACK } }))
    await openAndAllow()
    await waitFor(() => expect(reauth.isOpen()).toBe(true))

    act(() => reauth.settle(false))
    await screen.findByText(/Confirm it is you/)
    expect(assign).not.toHaveBeenCalled()
    expect(approvals()).toHaveLength(1)
    expect(screen.queryByRole('button', { name: 'Sign in again' })).toBeNull()
    const allow = screen.getByRole('button', { name: 'Allow' }) as HTMLButtonElement
    expect(allow.disabled).toBe(false)

    await userEvent.click(allow)
    await waitFor(() => expect(assign).toHaveBeenCalledWith(CALLBACK))
  })
})
