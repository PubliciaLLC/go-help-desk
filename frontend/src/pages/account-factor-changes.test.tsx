import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError, type AxiosResponse } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { ConnectionView } from '@/api/types'
import type { Passkey } from '@/api/passkeys'

// S1, the Account page's factor flows. A factor change ends other sessions
// only when the person ticks a box; the boxes start unticked each time a dialog
// or form opens; the apps box is offered only to a person with apps; and a
// change that leaves this session needing a factor sends it to the cleanup
// screen.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/account' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/api/passkeys', async (orig) => {
  const actual = await orig<typeof import('@/api/passkeys')>()
  return {
    ...actual,
    listPasskeys: vi.fn(),
    addPasskey: vi.fn(),
    // A plain add fetches the options first (#632); no network here.
    prepareRegistration: vi.fn(async () => ({
      options: {} as PublicKeyCredentialCreationOptions,
      fetchedAt: Date.now(),
      rotation: 0,
      proved: false,
    })),
    removePasskey: vi.fn(),
    signInWithPasskey: vi.fn(),
    browserSupportsPasskeys: vi.fn(() => true),
  }
})
vi.mock('@/api/auth', () => ({
  getMe: vi.fn(),
  changePassword: vi.fn(),
  enrollMFAStart: vi.fn(),
  enrollMFAConfirm: vi.fn(),
  verifyMFA: vi.fn(),
  logout: vi.fn(),
}))
vi.mock('@/api/endUnverified', () => ({ endUnverifiedSessions: vi.fn() }))
vi.mock('@/lib/mfaCleanup', () => ({ openMfaCleanup: vi.fn() }))
vi.mock('@/lib/enrolNow', () => ({ openEnrolNow: vi.fn() }))
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'
import { listPasskeys, addPasskey, removePasskey, signInWithPasskey } from '@/api/passkeys'
import { enrollMFAStart, enrollMFAConfirm } from '@/api/auth'
import { endUnverifiedSessions } from '@/api/endUnverified'
import { openMfaCleanup } from '@/lib/mfaCleanup'
import { openEnrolNow } from '@/lib/enrolNow'

const SESSIONS = 'Sign out my other sessions'
const APPS = 'Also disconnect connected apps'
const ONLY_PASSWORD_LINE = 'Other sessions that did not use a second step you keep are signed out too.'
const OWN_PASSKEY_LINE = 'If this session signed in with this passkey, afterwards it must verify with another second step or sign in again.'
const LAST_FACTOR_HINT = 'If your role requires a second step, you will set up a new one straight away.'

const KEY: Passkey = {
  id: 'pk-1', name: 'iPhone', transports: ['internal'], backup_eligible: true, backup_state: true,
  created_at: '2026-09-01T10:00:00Z', last_used_at: null,
}
const KEY2: Passkey = { ...KEY, id: 'pk-2', name: 'Laptop' }

const conn = (over: Partial<ConnectionView> = {}): ConnectionView => ({
  id: '11111111-1111-4111-8111-111111111111', client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' },
  scopes: ['tickets:read'], created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
  ...over,
})

let apps: ConnectionView[]

function refused(status: number, code: string, message: string): AxiosError {
  return new AxiosError(message, String(status), undefined, undefined, {
    status, data: { error: { code, message } },
  } as AxiosResponse)
}

function signedIn(over: { mfa_enabled?: boolean } = {}) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam', role: 'user', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', connections_enabled: true,
      mcp_url: 'https://help.example/mcp', ...over,
    },
  })
}

beforeEach(() => {
  apps = []
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/me/connections' ? apps : [] })) as never)
  vi.mocked(listPasskeys).mockResolvedValue([])
  vi.mocked(enrollMFAStart).mockResolvedValue({ secret: 'ABCD', qr_url: '', qr_data_url: '' })
})
afterEach(() => {
  vi.clearAllMocks()
  vi.restoreAllMocks()
})

const dialog = () => screen.findByRole('dialog')

// The page hands over both boxes; the flags that were NOT ticked are dropped
// on the way to the wire (see api tests). What was ticked is what is compared.
const ticked = (o: Record<string, boolean>) => Object.fromEntries(Object.entries(o).filter(([, v]) => v))
function lastEnrollCall() {
  const call = vi.mocked(enrollMFAConfirm).mock.lastCall!
  return [call[0], ticked(call[1] as Record<string, boolean>)] as const
}

async function openRemove(name: string) {
  await userEvent.click(await screen.findByRole('button', { name: `Remove ${name}` }))
  return dialog()
}

describe('removing a passkey: the dialog', () => {
  it('has both boxes, unticked, when the person has apps; names the apps', async () => {
    signedIn()
    apps = [conn(), conn({ id: '22222222-2222-4222-8222-222222222222', client_name: '' })]
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    expect((within(d).getByRole('checkbox', { name: SESSIONS }) as HTMLInputElement).checked).toBe(false)
    expect((within(d).getByRole('checkbox', { name: APPS }) as HTMLInputElement).checked).toBe(false)
    expect(within(d).getByText('Claude')).toBeTruthy()
    expect(within(d).getByText('Unnamed app')).toBeTruthy()
  })

  it('has no apps box when the person holds no apps, but still has the sessions box', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    expect(within(d).getByRole('checkbox', { name: SESSIONS })).toBeTruthy()
    expect(within(d).queryByRole('checkbox', { name: APPS })).toBeNull()
  })

  it('says what ends, the password-only line, and the line for this session', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    expect(within(d).getByText(/Other sessions that signed in with this passkey/)).toBeTruthy()
    expect(within(d).getByText(ONLY_PASSWORD_LINE)).toBeTruthy()
    expect(within(d).getByText(OWN_PASSKEY_LINE)).toBeTruthy()
  })

  it('sends no flag when nothing is ticked: the call is the one it always was', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(removePasskey).toHaveBeenCalledWith('pk-1'))
  })

  it('sends each box only when ticked', async () => {
    signedIn()
    apps = [conn()]
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 3, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('checkbox', { name: SESSIONS }))
    await userEvent.click(within(d).getByRole('checkbox', { name: APPS }))
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(removePasskey).toHaveBeenCalledWith('pk-1', { disconnectOtherSessions: true, disconnectApps: true }))
  })

  it('resets both boxes to unticked each time it is opened', async () => {
    signedIn()
    apps = [conn()]
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    renderWithQuery(<AccountPage />)
    let d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('checkbox', { name: SESSIONS }))
    await userEvent.click(within(d).getByRole('checkbox', { name: APPS }))
    await userEvent.click(within(d).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    d = await openRemove('iPhone')
    expect((within(d).getByRole('checkbox', { name: SESSIONS }) as HTMLInputElement).checked).toBe(false)
    expect((within(d).getByRole('checkbox', { name: APPS }) as HTMLInputElement).checked).toBe(false)
  })

  it('a removal that signed out other sessions says how many, from the passkey', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 2, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('2 sessions that signed in with "iPhone" were signed out.')).toBeTruthy()
  })

  it('a removal that signed out nobody else says so', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('No other session had used it.')).toBeTruthy()
  })

  it('with the sessions box ticked, says how many other sessions were signed out', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 3, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('checkbox', { name: SESSIONS }))
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('3 other sessions were signed out.')).toBeTruthy()
  })

  it('when this session was left needing a factor, goes to the cleanup screen and says the key was its own', async () => {
    signedIn()
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: true })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(openMfaCleanup).toHaveBeenCalledWith({ removedPasskey: true }))
  })

  it('a 409 for the role passkey rule shows in the dialog, nothing is removed, and the dialog stays open', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(listPasskeys).mockResolvedValue([KEY])
    vi.mocked(removePasskey).mockRejectedValue(refused(409, 'last_passkey_required', 'the role needs a passkey'))
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await within(d).findByText('Your role requires a passkey. Add another passkey before removing this one.')).toBeTruthy()
    expect(screen.getByRole('dialog')).toBeTruthy()
    expect(within(screen.getByRole('dialog')).getByText(/"iPhone" will stop working/)).toBeTruthy()
    expect(openMfaCleanup).not.toHaveBeenCalled()
  })

  it('the last factor: the dialog says a new second step is set up straight away when the role requires one', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValue([KEY])
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    expect(within(d).getByText(LAST_FACTOR_HINT)).toBeTruthy()
  })

  it('a removal that is not the last factor has no hint', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValue([KEY, KEY2])
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    expect(within(d).queryByText(LAST_FACTOR_HINT)).toBeNull()
  })

  it('removing the last factor and owing a second step: goes to the sign-in page to set one up', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValueOnce([KEY]).mockResolvedValue([])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false, mfa_enrollment_needed: true })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(openEnrolNow).toHaveBeenCalledWith('enrol_now'))
    expect(openMfaCleanup).not.toHaveBeenCalled()
  })

  it('removing the last passkey of a passkey-required role owes a passkey: goes to the passkey enrolment step', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValueOnce([KEY]).mockResolvedValue([])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false, passkey_enrollment_needed: true })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(openEnrolNow).toHaveBeenCalledWith('enrol_now_passkey'))
  })

  it('removing the last factor, allowed: says signing in now needs only the password', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValueOnce([KEY]).mockResolvedValue([])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('You removed your last second factor. Signing in now needs only your password.')).toBeTruthy()
  })

  it('removing the last factor as a single sign-on caller in a required role: says a second step is needed at the next password sign-in', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValueOnce([KEY]).mockResolvedValue([])
    vi.mocked(removePasskey).mockResolvedValue({ sessions_ended: 0, caller_restricted: false, second_step_at_next_sign_in: true })
    renderWithQuery(<AccountPage />)
    const d = await openRemove('iPhone')
    await userEvent.click(within(d).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('Your role requires a second step when you sign in with a password. You can add one here.')).toBeTruthy()
    expect(screen.queryByText('You removed your last second factor. Signing in now needs only your password.')).toBeNull()
  })
})

describe('adding a passkey', () => {
  it('a later add beside an authenticator app: apps box only, no sessions box, no end step', async () => {
    signedIn({ mfa_enabled: true })
    apps = [conn()]
    vi.mocked(addPasskey).mockResolvedValue({ sessions_ended: 0 })
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    const form = screen.getByLabelText('Name this key').closest('form')!
    expect(within(form).getByRole('checkbox', { name: APPS })).toBeTruthy()
    expect(within(form).queryByRole('checkbox', { name: SESSIONS })).toBeNull()
    await userEvent.type(screen.getByLabelText('Name this key'), 'Laptop')
    await userEvent.click(within(form).getByRole('checkbox', { name: APPS }))
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))
    await waitFor(() => expect(addPasskey).toHaveBeenCalledWith('Laptop', { disconnectApps: true }, expect.anything()))
    expect(await screen.findByText('Your connected apps were disconnected.')).toBeTruthy()
    expect(screen.queryByRole('group', { name: 'Sessions that did not use MFA' })).toBeNull()
  })

  it('sends no flag, and no apps box is shown, when the person holds no apps', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(addPasskey).mockResolvedValue({ sessions_ended: 0 })
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    // The password section has its own box with the same label; this is the passkey form's.
    const form = screen.getByLabelText('Name this key').closest('form')!
    expect(within(form).queryByRole('checkbox', { name: APPS })).toBeNull()
    await userEvent.type(screen.getByLabelText('Name this key'), 'Laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))
    await waitFor(() => expect(addPasskey).toHaveBeenCalledWith('Laptop', {}, expect.anything()))
  })

  it('a first factor: says the second factor is on and how many other sessions were signed out, with no end step', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(addPasskey).mockResolvedValue({ sessions_ended: 2 })
    renderWithQuery(<AccountPage />)
    await screen.findByText('No passkeys yet.')
    await userEvent.type(screen.getByLabelText('Name this key'), 'Laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))
    expect(await screen.findByText('Your second factor is on.')).toBeTruthy()
    expect(screen.getByText('2 other sessions that did not use a second step were signed out.')).toBeTruthy()
    expect(screen.queryByRole('group', { name: 'Sessions that did not use MFA' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'End sessions that did not use MFA' })).toBeNull()
  })
})

describe('the authenticator app', () => {
  it('a first factor: the apps box is on the form, with no sessions box', async () => {
    signedIn({ mfa_enabled: false })
    apps = [conn()]
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Set up an authenticator app' }))
    const form = (await screen.findByLabelText('Enter the six-digit code to finish')).closest('form')!
    expect(within(form).getByRole('checkbox', { name: APPS })).toBeTruthy()
    expect(within(form).queryByRole('checkbox', { name: SESSIONS })).toBeNull()
  })

  it('a first factor: confirms with no flags when unticked, then says the second factor is on and how many were signed out', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: false, sessions_ended: 2, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Finish setup' }))
    await waitFor(() => expect(enrollMFAConfirm).toHaveBeenCalledWith('123456'))
    expect(await screen.findByText('Your second factor is on.')).toBeTruthy()
    expect(screen.getByText('2 other sessions that did not use a second step were signed out.')).toBeTruthy()
    expect(screen.queryByRole('group', { name: 'Sessions that did not use MFA' })).toBeNull()
  })

  it('a later add (a passkey on the account, no app yet): no restricted sentence and no end step', async () => {
    signedIn({ mfa_enabled: false })
    vi.mocked(listPasskeys).mockResolvedValue([KEY])
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: false, sessions_ended: 0, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Finish setup' }))
    await waitFor(() => expect(enrollMFAConfirm).toHaveBeenCalled())
    await waitFor(() => expect(screen.queryByLabelText('Enter the six-digit code to finish')).toBeNull())
    expect(screen.queryByText('Your second factor is on.')).toBeNull()
    expect(screen.queryByRole('group', { name: 'Sessions that did not use MFA' })).toBeNull()
  })

  it('an apps box ticked on a first factor sends disconnect_apps and says the apps went', async () => {
    signedIn({ mfa_enabled: false })
    apps = [conn()]
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: false, sessions_ended: 0, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    const form = screen.getByLabelText('Enter the six-digit code to finish').closest('form')!
    await userEvent.click(within(form).getByRole('checkbox', { name: APPS }))
    await userEvent.click(within(form).getByRole('button', { name: 'Finish setup' }))
    await waitFor(() => expect(enrollMFAConfirm).toHaveBeenCalled())
    expect(lastEnrollCall()).toEqual(['123456', { disconnectApps: true }])
    expect(await screen.findByText('Your connected apps were disconnected.')).toBeTruthy()
  })

  it('replacing: the warning, the two boxes, and the replace confirm sends only the ticked flags', async () => {
    signedIn({ mfa_enabled: true })
    apps = [conn()]
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: true, sessions_ended: 2, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Replace authenticator app' }))
    const form = (await screen.findByLabelText('Enter the six-digit code to finish')).closest('form')!
    expect(within(form).getByRole('checkbox', { name: SESSIONS })).toBeTruthy()
    expect((within(form).getByRole('checkbox', { name: SESSIONS }) as HTMLInputElement).checked).toBe(false)
    expect((within(form).getByRole('checkbox', { name: APPS }) as HTMLInputElement).checked).toBe(false)
    await userEvent.click(within(form).getByRole('checkbox', { name: SESSIONS }))
    await userEvent.type(within(form).getByLabelText('Enter the six-digit code to finish'), '654321')
    await userEvent.click(within(form).getByRole('button', { name: 'Finish replacing' }))
    await waitFor(() => expect(enrollMFAConfirm).toHaveBeenCalled())
    expect(lastEnrollCall()).toEqual(['654321', { disconnectOtherSessions: true }])
    expect(await screen.findByText('2 other sessions were signed out.')).toBeTruthy()
  })

  it('replacing with the other sessions unticked: the signed-out line names the old app', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: true, sessions_ended: 2, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Replace authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '654321')
    await userEvent.click(screen.getByRole('button', { name: 'Finish replacing' }))
    expect(await screen.findByText('2 sessions that signed in with your old authenticator app were signed out.')).toBeTruthy()
  })

  it('a replacement that left this session needing a factor goes to the cleanup screen', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: true, sessions_ended: 0, caller_restricted: true })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Replace authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '654321')
    await userEvent.click(screen.getByRole('button', { name: 'Finish replacing' }))
    await waitFor(() => expect(openMfaCleanup).toHaveBeenCalledWith({ removedPasskey: false }))
  })

  it('replacing that signed out sessions says how many, from the old app, with no end step', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(enrollMFAConfirm).mockResolvedValue({ replaced: true, sessions_ended: 4, caller_restricted: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Replace authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '654321')
    await userEvent.click(screen.getByRole('button', { name: 'Finish replacing' }))
    expect(await screen.findByText('4 sessions that signed in with your old authenticator app were signed out.')).toBeTruthy()
    expect(screen.queryByRole('group', { name: 'Sessions that did not use MFA' })).toBeNull()
  })
})

describe('ending the sessions that did not use MFA', () => {
  it('stays available in Sign out everywhere, with an account that has a second factor', async () => {
    signedIn({ mfa_enabled: true })
    vi.mocked(endUnverifiedSessions).mockResolvedValue({ sessions_ended: 0, connections_ended: 0, signed_out: false })
    renderWithQuery(<AccountPage />)
    const section = (await screen.findByRole('heading', { name: 'Sign out everywhere' })).closest('section')!
    await userEvent.click(within(section).getByRole('button', { name: 'End sessions that did not use MFA' }))
    await waitFor(() => expect(endUnverifiedSessions).toHaveBeenCalledWith({ disconnectApps: false }))
    expect(await within(section).findByText('Ended 0 sessions.')).toBeTruthy()
  })
})

describe('the first-factor and replace flows still call the right routes', () => {
  it('the enrolment start is the same call it was', async () => {
    signedIn({ mfa_enabled: false })
    renderWithQuery(<AccountPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Set up an authenticator app' }))
    await waitFor(() => expect(enrollMFAStart).toHaveBeenCalledTimes(1))
    expect(removePasskey).not.toHaveBeenCalled()
    expect(signInWithPasskey).not.toHaveBeenCalled()
  })
})
