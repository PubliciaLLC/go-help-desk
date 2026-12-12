import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// An administrator who signs in only through an identity provider and holds no
// password, authenticator or passkey has nothing to confirm with when the
// provider is down. /me says so (`needs_backup_factor`) and the Account page
// tells them how to fix it.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/account' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/api/passkeys', async (orig) => {
  const actual = await orig<typeof import('@/api/passkeys')>()
  // A plain add fetches the options first (#632); no network here.
  const prepared = async () => ({ options: {} as PublicKeyCredentialCreationOptions, fetchedAt: Date.now(), rotation: 0, proved: false })
  return { ...actual, listPasskeys: vi.fn().mockResolvedValue([]), addPasskey: vi.fn().mockResolvedValue({ sessions_ended: 0 }), prepareRegistration: vi.fn(prepared), browserSupportsPasskeys: vi.fn(() => true) }
})
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'
import { addPasskey } from '@/api/passkeys'

const NOTICE = "Add an authenticator app or a passkey, so you can confirm it's you if your identity provider is unavailable."

function signedIn(extra: object) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'ada@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', ...extra,
    },
  })
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: [] } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('the backup factor notice', () => {
  it('is shown when /me says the account needs one', async () => {
    signedIn({ needs_backup_factor: true })
    renderWithQuery(<AccountPage />)
    const note = await screen.findByRole('note')
    expect(note.textContent).toContain(NOTICE)
  })

  it.each([[{ needs_backup_factor: false }], [{}]])('is not shown for %j', async (extra) => {
    signedIn(extra)
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    expect(screen.queryByText(NOTICE)).toBeNull()
  })
})

// Having done what the notice asks, the notice goes, without a reload.
describe('the notice after the person has done what it asks', () => {
  it('goes when an authenticator app is enrolled', async () => {
    signedIn({ needs_backup_factor: true })
    const post = vi.spyOn(api, 'post').mockImplementation(((url: string) =>
      Promise.resolve({ data: url === '/me/mfa/enroll'
        ? { secret: 'ABCD', qr_url: '', qr_data_url: '' }
        : { replaced: false, sessions_ended: 0, caller_restricted: false } })) as never)
    renderWithQuery(<AccountPage />)
    expect((await screen.findByRole('note')).textContent).toContain(NOTICE)

    await userEvent.click(screen.getByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Finish setup' }))

    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/mfa/enroll/confirm', { code: '123456' }))
    await waitFor(() => expect(screen.queryByText(NOTICE)).toBeNull())
    expect(useAuthStore.getState().user?.needs_backup_factor).toBe(false)
  })

  it('goes when a passkey is added', async () => {
    signedIn({ needs_backup_factor: true })
    renderWithQuery(<AccountPage />)
    expect((await screen.findByRole('note')).textContent).toContain(NOTICE)

    await userEvent.type(await screen.findByLabelText('Name this key'), 'Laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))

    await waitFor(() => expect(addPasskey).toHaveBeenCalledWith('Laptop', {}, expect.anything()))
    await waitFor(() => expect(screen.queryByText(NOTICE)).toBeNull())
    expect(useAuthStore.getState().user?.needs_backup_factor).toBe(false)
  })

  it('stays when the passkey could not be added', async () => {
    signedIn({ needs_backup_factor: true })
    vi.mocked(addPasskey).mockRejectedValueOnce(new Error('no'))
    renderWithQuery(<AccountPage />)
    await userEvent.type(await screen.findByLabelText('Name this key'), 'Laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))
    await waitFor(() => expect(addPasskey).toHaveBeenCalled())
    expect(within(await screen.findByRole('note')).getByText(NOTICE)).toBeTruthy()
  })
})
