import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { DISMISS_PREFIX } from '@/lib/noticeDismissal'
import { RETURN_TO_AT_KEY, RETURN_TO_KEY } from '@/lib/returnTo'

// 1.3.0: a person whose session was borrowed needs a way to end it that does not
// depend on a password they may not have. POST /me/sessions/revoke ends every
// session, this one included; API keys are not touched.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/account' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/api/passkeys', async (orig) => {
  const actual = await orig<typeof import('@/api/passkeys')>()
  return { ...actual, listPasskeys: vi.fn().mockResolvedValue([]), browserSupportsPasskeys: vi.fn(() => true) }
})
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'

const original = window.location
let keys: unknown[]

beforeEach(() => {
  keys = []
  Object.defineProperty(window, 'location', { configurable: true, writable: true, value: { pathname: '/account', href: '' } })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/me/api-keys' ? keys : [] })) as never)
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'ada@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', can_create_api_keys: true,
    },
  })
})
afterEach(() => {
  vi.restoreAllMocks()
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

async function ask() {
  renderWithQuery(<AccountPage />)
  await userEvent.click(await screen.findByRole('button', { name: 'Sign out everywhere' }))
  return screen.findByRole('dialog')
}

describe('sign out everywhere', () => {
  it('asks first, and says what it does and does not end', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    const dialog = await ask()
    expect(within(dialog).getByText(/Ends every session, including this one\. API keys are not affected; manage them under/)).toBeTruthy()
    expect(within(dialog).getByRole('link', { name: 'API keys' }).getAttribute('href')).toBe('#api-keys')
    expect(post).not.toHaveBeenCalled()
  })

  it('cancel does nothing', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    const dialog = await ask()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(post).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('confirming revokes, forgets this tab and goes to the sign-in page', async () => {
    sessionStorage.setItem(DISMISS_PREFIX + 'passkeys|config|', '1')
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    const dialog = await ask()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/sessions/revoke'))
    await waitFor(() => expect(window.location.href).toBe('/login'))
    expect(useAuthStore.getState().user).toBeNull()
    expect(sessionStorage.getItem(DISMISS_PREFIX + 'passkeys|config|')).toBeNull()
  })

  it('forgets where this tab was going, so the next person is not sent there', async () => {
    // Seeded directly: these tests replace window.location, which the helper reads.
    sessionStorage.setItem(RETURN_TO_KEY, '/admin/users?page=2')
    sessionStorage.setItem(RETURN_TO_AT_KEY, String(Date.now()))
    vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    const dialog = await ask()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    await waitFor(() => expect(window.location.href).toBe('/login'))
    expect(sessionStorage.getItem(RETURN_TO_KEY)).toBeNull()
    expect(sessionStorage.getItem(RETURN_TO_AT_KEY)).toBeNull()
  })

  it('a refusal stays in the dialog and signs nobody out', async () => {
    vi.spyOn(api, 'post').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Could not end the sessions.' } } },
    }))
    const dialog = await ask()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Could not end the sessions.')
    expect(window.location.href).toBe('')
    expect(useAuthStore.getState().user).not.toBeNull()
  })

  // A requester who still holds a key has the section (to revoke it), so the
  // confirmation can point at it. Decided from the same read, not from the page.
  it('links to the API keys for a requester who still holds one', async () => {
    keys = [{ id: 'k-1', name: 'old', user_id: 'u-2', created_by: 'u-1', scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z' }]
    useAuthStore.setState({
      user: { id: 'u-2', email: 'r@example.com', display_name: 'R', role: 'user', mfa_enabled: false, created_at: '', updated_at: '' },
    })
    const dialog = await ask()
    expect(within(dialog).getByRole('link', { name: 'API keys' }).getAttribute('href')).toBe('#api-keys')
  })

  it('links to the API keys only when the page has them', async () => {
    useAuthStore.setState({
      user: { id: 'u-2', email: 'r@example.com', display_name: 'R', role: 'user', mfa_enabled: false, created_at: '', updated_at: '' },
    })
    const dialog = await ask()
    expect(within(dialog).queryByRole('link', { name: 'API keys' })).toBeNull()
    expect(within(dialog).getByText(/API keys are not affected/)).toBeTruthy()
  })
})
