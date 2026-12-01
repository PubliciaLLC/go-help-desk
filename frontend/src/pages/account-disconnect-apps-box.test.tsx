import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { ConnectionView } from '@/api/types'

// "Also disconnect connected apps" (H6): on Change password and on Sign out
// everywhere. Ticked to begin with, because the people who change a password or
// end every session do it because something may be wrong, and the safe answer
// is the default. Offered while connecting is on or the person holds an app
// (ending access is never switched off); otherwise there is nothing to ask.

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
const BOX = 'Also disconnect connected apps'
const held: ConnectionView = {
  id: '11111111-1111-4111-8111-111111111111', client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read'], created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
}
const person = {
  id: 'u-1', email: 'rita@example.com', display_name: 'Rita', role: 'user' as const, mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}
let list: ConnectionView[]

beforeEach(() => {
  list = []
  Object.defineProperty(window, 'location', { configurable: true, writable: true, value: { pathname: '/account', href: '' } })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/me/connections' ? list : [] })) as never)
  useAuthStore.setState({ user: { ...person, connections_enabled: true, mcp_url: 'https://help.example/mcp' } })
})
afterEach(() => {
  vi.restoreAllMocks()
  Object.defineProperty(window, 'location', { value: original, writable: true, configurable: true })
})

async function fillAndSubmitPassword() {
  await userEvent.type(await screen.findByLabelText('Current password'), 'old-password-1')
  await userEvent.type(screen.getByLabelText('New password'), 'new-password-2')
  await userEvent.type(screen.getByLabelText('Confirm new password'), 'new-password-2')
  await userEvent.click(screen.getByRole('button', { name: 'Change password' }))
}

const passwordForm = async () => (await screen.findByLabelText('Current password')).closest('form')!

describe('Change password', () => {
  it('has the box, ticked, and sends disconnect_apps true', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    const box = within(await passwordForm()).getByRole('checkbox', { name: BOX }) as HTMLInputElement
    expect(box.checked).toBe(true)
    await fillAndSubmitPassword()
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ current_password: 'old-password-1', new_password: 'new-password-2', disconnect_apps: true })
  })

  it('unticked, sends disconnect_apps false', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await userEvent.click(within(await passwordForm()).getByRole('checkbox', { name: BOX }))
    await fillAndSubmitPassword()
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect((patch.mock.calls[0][1] as Record<string, unknown>).disconnect_apps).toBe(false)
  })

  it('says the apps were disconnected, and reads the list again, when there were some', async () => {
    list = [held]
    vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await within(await passwordForm()).findByRole('checkbox', { name: BOX })
    await fillAndSubmitPassword()
    expect(await screen.findByText('Password changed. Your connected apps were disconnected.')).toBeTruthy()
    list = []
    await waitFor(() => expect(vi.mocked(api.get).mock.calls.filter(([u]) => u === '/me/connections').length).toBeGreaterThan(1))
  })

  it('says only that the password changed when the box was unticked', async () => {
    list = [held]
    vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await userEvent.click(within(await passwordForm()).getByRole('checkbox', { name: BOX }))
    await fillAndSubmitPassword()
    expect((await screen.findByText(/Password changed\./)).textContent).toBe('Password changed.')
  })

  it('is there while an app is still held after connecting was switched off', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: false } })
    list = [held]
    renderWithQuery(<AccountPage />)
    expect(await within(await passwordForm()).findByRole('checkbox', { name: BOX })).toBeTruthy()
  })

  it('is not there when connecting is off and nothing is held, and nothing about it is sent', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: false } })
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    const form = await passwordForm()
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/me/connections'))
    expect(within(form).queryByRole('checkbox', { name: BOX })).toBeNull()
    await fillAndSubmitPassword()
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(Object.keys(patch.mock.calls[0][1] as object).sort()).toEqual(['current_password', 'new_password'])
  })
})

async function openSignOut() {
  await userEvent.click(await screen.findByRole('button', { name: 'Sign out everywhere' }))
  return screen.findByRole('dialog')
}

describe('Sign out everywhere', () => {
  it('has the box, ticked, and sends disconnect_apps true', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    const dialog = await openSignOut()
    expect((within(dialog).getByRole('checkbox', { name: BOX }) as HTMLInputElement).checked).toBe(true)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/sessions/revoke', { disconnect_apps: true }))
  })

  it('unticked, sends disconnect_apps false', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    const dialog = await openSignOut()
    await userEvent.click(within(dialog).getByRole('checkbox', { name: BOX }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/sessions/revoke', { disconnect_apps: false }))
  })

  it('is ticked again each time the dialog is opened', async () => {
    renderWithQuery(<AccountPage />)
    let dialog = await openSignOut()
    await userEvent.click(within(dialog).getByRole('checkbox', { name: BOX }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    dialog = await openSignOut()
    expect((within(dialog).getByRole('checkbox', { name: BOX }) as HTMLInputElement).checked).toBe(true)
  })

  it('is not there, and no body is sent, when connecting is off and nothing is held', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: false } })
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/me/connections'))
    const dialog = await openSignOut()
    expect(within(dialog).queryByRole('checkbox', { name: BOX })).toBeNull()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/sessions/revoke'))
  })

  // The server ends the apps first and, if it cannot, ends no session: the
  // person must not be left thinking they were signed out.
  it('apps_not_disconnected says nobody was signed out, and signs nobody out here either', async () => {
    vi.spyOn(api, 'post').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 500, data: { error: { code: 'apps_not_disconnected', message: 'could not' } } },
    }))
    renderWithQuery(<AccountPage />)
    const dialog = await openSignOut()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out everywhere' }))
    const alert = await within(dialog).findByRole('alert')
    expect(alert.textContent).toMatch(/Nobody was signed out/)
    expect(alert.textContent).toMatch(/connected apps could not be disconnected/)
    expect(window.location.href).toBe('')
    expect(useAuthStore.getState().user).not.toBeNull()
    // Still there to try again.
    expect(within(dialog).getByRole('button', { name: 'Sign out everywhere' })).toBeTruthy()
  })
})
