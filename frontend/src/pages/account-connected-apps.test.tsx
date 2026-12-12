import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { ConnectionView } from '@/api/types'

// Account -> Connected apps. Every person sees the apps they have allowed,
// and can end them, whether or not connecting is switched on: ending access is
// never switched off.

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
  return { ...actual, listPasskeys: vi.fn().mockResolvedValue([]), addPasskey: vi.fn().mockResolvedValue(undefined), prepareRegistration: vi.fn(prepared), browserSupportsPasskeys: vi.fn(() => true) }
})
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'

const A = '11111111-1111-4111-8111-111111111111'
const B = '22222222-2222-4222-8222-222222222222'

function conn(over: Partial<ConnectionView> = {}): ConnectionView {
  return {
    id: A,
    client_name: 'Claude',
    redirect: { kind: 'web', host: 'claude.ai' },
    scopes: ['tickets:read'],
    created_at: '2026-01-02T10:00:00Z',
    expires_at: '2026-04-02T10:00:00Z',
    last_used_at: null,
    ...over,
  }
}

let list: ConnectionView[] | 'fail'
const person = {
  id: 'u-1', email: 'rita@example.com', display_name: 'Rita', role: 'user' as const, mfa_enabled: false,
  created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
}

beforeEach(() => {
  list = []
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/me/connections') {
      return list === 'fail'
        ? Promise.reject(Object.assign(new Error('x'), { isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Could not list.' } } } }))
        : Promise.resolve({ data: list })
    }
    return Promise.resolve({ data: [] })
  }) as never)
  useAuthStore.setState({ user: { ...person, connections_enabled: true, mcp_url: 'https://help.example/mcp' } })
})
afterEach(() => vi.restoreAllMocks())

const section = async () => (await screen.findByRole('heading', { name: 'Connected apps' })).closest('section')!

describe('the list', () => {
  it('says, for each app, its name, where it returns, what it may do, and its dates', async () => {
    list = [
      conn({ last_used_at: new Date(Date.now() - 3 * 3600_000).toISOString() }),
      conn({ id: B, client_name: 'Inspector', redirect: { kind: 'loopback', host: '127.0.0.1' }, scopes: ['tickets:read', 'tickets:write'] }),
    ]
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    const claude = (await s.findByText('Claude')).closest('li')!
    expect(claude.textContent).toContain('claude.ai')
    expect(claude.textContent).toContain('Read only')
    expect(claude.textContent).toContain('3 hours ago')
    expect(claude.textContent).toContain(new Date('2026-01-02T10:00:00Z').toLocaleDateString())
    expect(claude.textContent).toContain(new Date('2026-04-02T10:00:00Z').toLocaleDateString())
    const inspector = s.getByText('Inspector').closest('li')!
    expect(inspector.textContent).toContain('an app on this computer')
    expect(inspector.textContent).not.toContain('127.0.0.1')
    expect(inspector.textContent).toContain('Read and write')
    expect(inspector.textContent).toMatch(/last used never/i)
  })

  it('renders what an app called itself as text, never as markup', async () => {
    list = [conn({ client_name: '<img src=x onerror=alert(1)>Claude', redirect: { kind: 'web', host: '<b>evil</b>.example' } })]
    renderWithQuery(<AccountPage />)
    const s = await section()
    await within(s).findByText(/onerror=alert\(1\)/)
    expect(s.querySelector('img')).toBeNull()
    expect(s.querySelector('b')).toBeNull()
  })

  it('names an app that gave no name', async () => {
    list = [conn({ client_name: '' })]
    renderWithQuery(<AccountPage />)
    expect(await within(await section()).findByText('An app that did not give a name')).toBeTruthy()
  })
})

describe('Disconnect', () => {
  it('asks first, then ends that one connection and refreshes the list', async () => {
    list = [conn(), conn({ id: B, client_name: 'Inspector' })]
    const del = vi.spyOn(api, 'delete').mockImplementation((async () => {
      list = list === 'fail' ? list : list.filter((c) => c.id !== A)
      return { data: undefined }
    }) as never)
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    await userEvent.click(await s.findByRole('button', { name: 'Disconnect Claude' }))
    const dialog = await screen.findByRole('dialog')
    expect(del).not.toHaveBeenCalled()
    expect(dialog.textContent).toContain('Claude')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/me/connections/${A}`))
    await waitFor(() => expect(s.queryByText('Claude')).toBeNull())
    expect(s.getByText('Inspector')).toBeTruthy()
  })

  it('cancel ends nothing', async () => {
    list = [conn()]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await userEvent.click(await within(await section()).findByRole('button', { name: 'Disconnect Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    expect(del).not.toHaveBeenCalled()
  })

  it('a refusal stays in the dialog', async () => {
    list = [conn()]
    vi.spyOn(api, 'delete').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 404, data: { error: { code: 'not_found', message: 'Already gone.' } } },
    }))
    renderWithQuery(<AccountPage />)
    await userEvent.click(await within(await section()).findByRole('button', { name: 'Disconnect Claude' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Already gone.')
  })
})

describe('Disconnect all apps', () => {
  it('says how many, asks, and sends one call with no id', async () => {
    list = [conn(), conn({ id: B, client_name: 'Inspector' })]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 2 } } as never)
    renderWithQuery(<AccountPage />)
    await userEvent.click(await within(await section()).findByRole('button', { name: 'Disconnect all apps' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toMatch(/all 2 apps/)
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect all' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/connections'))
  })

  it('is not offered with nothing to disconnect', async () => {
    renderWithQuery(<AccountPage />)
    await section()
    expect(screen.queryByRole('button', { name: 'Disconnect all apps' })).toBeNull()
  })
})

describe('the address, and what never to paste', () => {
  it('shows the MCP address with a copy button that copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    expect(s.getByText('https://help.example/mcp')).toBeTruthy()
    expect(s.getByText(/Add this address in your AI assistant/)).toBeTruthy()
    await userEvent.click(s.getByRole('button', { name: 'Copy address' }))
    expect(writeText).toHaveBeenCalledWith('https://help.example/mcp')
    expect(await s.findByText('Copied')).toBeTruthy()
  })

  it('says never to paste a token or a secret into a chat, and that the app signs in itself', async () => {
    renderWithQuery(<AccountPage />)
    const text = (await section()).textContent ?? ''
    expect(text).toMatch(/Never paste a token, a password, a cookie or any other secret into a chat/)
    expect(text).toMatch(/signs in by itself/)
  })

  it('says so when the clipboard is not available, and still shows the address to select', async () => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    await userEvent.click(s.getByRole('button', { name: 'Copy address' }))
    expect(await s.findByText(/Select the address and copy it/)).toBeTruthy()
  })
})

describe('switched off, or never on', () => {
  it('still lists the apps and ends them, but offers no address and says connecting is off', async () => {
    // Whatever address the server may still send, it is not offered while off.
    useAuthStore.setState({ user: { ...person, connections_enabled: false, mcp_url: 'https://help.example/mcp' } })
    list = [conn()]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    expect(await s.findByText('Claude')).toBeTruthy()
    expect(s.queryByRole('button', { name: 'Copy address' })).toBeNull()
    expect(s.queryByText('https://help.example/mcp')).toBeNull()
    expect(s.queryByText(/Never paste/)).toBeNull()
    expect(s.getByText(/switched off.*do not work now/i)).toBeTruthy()
    await userEvent.click(s.getByRole('button', { name: 'Disconnect Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/me/connections/${A}`))
  })

  it('a server that does not send the field reads as off, and still lists', async () => {
    useAuthStore.setState({ user: { ...person } })
    list = [conn()]
    renderWithQuery(<AccountPage />)
    expect(await within(await section()).findByText('Claude')).toBeTruthy()
  })

  it('has no section at all when it is off and there is nothing to end', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: false } })
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/me/connections'))
    expect(screen.queryByRole('heading', { name: 'Connected apps' })).toBeNull()
  })

  it('a list that cannot be read, for a person it is off for, shows nothing at all', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: false } })
    list = 'fail'
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/me/connections'))
    expect(screen.queryByRole('heading', { name: 'Connected apps' })).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('on, with nothing connected, says so and shows the address', async () => {
    renderWithQuery(<AccountPage />)
    const s = within(await section())
    expect(await s.findByText('No apps are connected.')).toBeTruthy()
    expect(s.getByText('https://help.example/mcp')).toBeTruthy()
  })

  it('does not show the address when the server sent none', async () => {
    useAuthStore.setState({ user: { ...person, connections_enabled: true } })
    renderWithQuery(<AccountPage />)
    await section()
    expect(screen.queryByRole('button', { name: 'Copy address' })).toBeNull()
  })

  it('a list that cannot be read is said inside the section, where the section is shown', async () => {
    list = 'fail'
    renderWithQuery(<AccountPage />)
    const s = await section()
    expect((await within(s).findByRole('alert')).textContent).toMatch(/Could not list/)
  })
})

// A first second factor ends the connections only when the person ticks "Also
// disconnect connected apps" on the form (S1: the change itself ends none). When
// ticked, the list is read again and the person is told, in the words the
// password change uses. A later factor ends nothing, and says nothing.
describe('the first second factor', () => {
  const ENDED = 'Your connected apps were disconnected.'
  const APPS = 'Also disconnect connected apps'
  function factorEndsTheList() {
    vi.spyOn(api, 'post').mockImplementation(((url: string, body?: { disconnect_apps?: boolean }) => {
      if (url === '/me/mfa/enroll') return Promise.resolve({ data: { secret: 'ABCD', qr_url: '', qr_data_url: '' } })
      if (url === '/me/mfa/enroll/confirm') {
        if (body?.disconnect_apps) list = []
        return Promise.resolve({ data: { replaced: false, sessions_ended: 0, caller_restricted: false } })
      }
      list = []
      return Promise.resolve({ data: undefined })
    }) as never)
  }
  const listReads = () => vi.mocked(api.get).mock.calls.filter(([url]) => url === '/me/connections').length

  it('an authenticator app, box ticked: the list is read again and the person is told', async () => {
    list = [conn()]
    factorEndsTheList()
    renderWithQuery(<AccountPage />)
    await within(await section()).findByText('Claude')
    const before = listReads()

    await userEvent.click(screen.getByRole('button', { name: 'Set up an authenticator app' }))
    const form = (await screen.findByLabelText('Enter the six-digit code to finish')).closest('form')!
    await userEvent.type(within(form).getByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(within(form).getByRole('checkbox', { name: APPS }))
    await userEvent.click(within(form).getByRole('button', { name: 'Finish setup' }))

    expect(await screen.findByText(ENDED)).toBeTruthy()
    await waitFor(() => expect(listReads()).toBeGreaterThan(before))
    await waitFor(async () => expect(within(await section()).queryByText('Claude')).toBeNull())
  })

  it('a passkey, box ticked: the list is read again and the person is told', async () => {
    const { addPasskey } = await import('@/api/passkeys')
    vi.mocked(addPasskey).mockImplementation(async (_name, opts) => {
      if (opts?.disconnectApps) list = []
      return { sessions_ended: 0 }
    })
    list = [conn()]
    renderWithQuery(<AccountPage />)
    await within(await section()).findByText('Claude')
    const before = listReads()

    const form = (await screen.findByLabelText('Name this key')).closest('form')!
    await userEvent.type(within(form).getByLabelText('Name this key'), 'Laptop')
    await userEvent.click(within(form).getByRole('checkbox', { name: APPS }))
    await userEvent.click(within(form).getByRole('button', { name: 'Add a passkey' }))

    expect(await screen.findByText(ENDED)).toBeTruthy()
    await waitFor(() => expect(listReads()).toBeGreaterThan(before))
  })

  it('box unticked: the change ends no apps, the list is not read to say so, and nothing is said', async () => {
    list = [conn()]
    factorEndsTheList()
    renderWithQuery(<AccountPage />)
    await within(await section()).findByText('Claude')
    await userEvent.click(screen.getByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Finish setup' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/me/mfa/enroll/confirm', { code: '123456' }))
    expect(screen.queryByText(ENDED)).toBeNull()
    expect(await within(await section()).findByText('Claude')).toBeTruthy()
  })

  it('with no apps, nothing is said', async () => {
    factorEndsTheList()
    renderWithQuery(<AccountPage />)
    await section()
    await userEvent.click(screen.getByRole('button', { name: 'Set up an authenticator app' }))
    await userEvent.type(await screen.findByLabelText('Enter the six-digit code to finish'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Finish setup' }))
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/me/mfa/enroll/confirm', { code: '123456' }))
    expect(screen.queryByText(ENDED)).toBeNull()
  })

  it('a later factor (a passkey beside an authenticator app) says nothing', async () => {
    useAuthStore.setState({ user: { ...person, mfa_enabled: true, connections_enabled: true, mcp_url: 'https://help.example/mcp' } })
    list = [conn()]
    renderWithQuery(<AccountPage />)
    await within(await section()).findByText('Claude')
    await userEvent.type(await screen.findByLabelText('Name this key'), 'Laptop')
    await userEvent.click(screen.getByRole('button', { name: 'Add a passkey' }))
    const { addPasskey } = await import('@/api/passkeys')
    await waitFor(() => expect(addPasskey).toHaveBeenCalled())
    expect(screen.queryByText(ENDED)).toBeNull()
  })
})
