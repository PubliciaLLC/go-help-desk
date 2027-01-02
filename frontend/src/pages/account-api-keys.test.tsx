import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { maxExpiryDate } from '@/lib/expiry'

// #450: staff manage their own API keys under Account, when an administrator
// has allowed it; administrators always can.
//
// 1.3.0 (C-03): every role lists and revokes its own keys, so a requester who
// still holds one (an upgraded install) can see and revoke it; a requester never
// creates one, and sees the section only while the list is not empty.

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
    listPasskeys: vi.fn().mockResolvedValue([]),
    browserSupportsPasskeys: vi.fn(() => true),
  }
})

vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'

function signedInAs(role: 'staff' | 'admin' | 'user', canCreate: boolean, maxYears = -1) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'sam@example.com', display_name: 'Sam', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
      // A requester's /me carries neither key field.
      ...(role === 'user' ? {} : { can_create_api_keys: canCreate, api_key_max_lifetime_years: maxYears }),
    },
  })
}

const SCOPES = [
  { scope: 'tickets:read', resource: 'tickets', action: 'read' },
  { scope: 'tickets:write', resource: 'tickets', action: 'write' },
]

const KEY = {
  id: 'k-1', name: 'my script', user_id: 'u-1', created_by: 'u-1', scopes: ['tickets:read'],
  created_at: '2026-01-01T00:00:00Z',
}

let keys: unknown[]
let get: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  keys = []
  get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/me/api-keys') return Promise.resolve({ data: keys })
    if (url === '/me/api-keys/scopes') return Promise.resolve({ data: SCOPES })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
})
afterEach(() => vi.restoreAllMocks())

const section = () => screen.findByRole('heading', { name: 'API keys' })

// The form sits behind the section's Add button (#871): open it as a person does.
async function openKeyForm() {
  await userEvent.click((await screen.findAllByRole('button', { name: 'Add new key' }))[0])
}

describe('API keys on the account page', () => {
  it('lets staff create one when allowed, with an expiry, and shows the token once', async () => {
    signedInAs('staff', true)
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { id: 'k-2', name: 'ci', token: 'GHD_secret' } } as never)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()

    await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    await userEvent.type(screen.getByLabelText(/expires/i), '2099-03-04')
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))

    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][0]).toBe('/me/api-keys')
    const body = post.mock.calls[0][1] as { name: string; scopes: string[]; expires_at: string }
    expect(body.name).toBe('ci')
    expect(body.scopes).toEqual(['tickets:read'])
    // The end of that day in the person's own time zone, as an instant.
    expect(body.expires_at).toBe(new Date('2099-03-04T23:59:59').toISOString())
    expect(await screen.findByText('GHD_secret')).toBeTruthy()
  })

  it('sends no expiry when the field is left empty', async () => {
    signedInAs('staff', true)
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { id: 'k-2', name: 'ci', token: 'GHD_secret' } } as never)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()
    await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    // What goes over the wire: undefined is dropped by JSON.
    expect(JSON.parse(JSON.stringify(post.mock.calls[0][1]))).not.toHaveProperty('expires_at')
  })

  it('offers only the scopes the server lists for this role', async () => {
    signedInAs('staff', true)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()
    expect(await screen.findByRole('checkbox', { name: 'tickets:write' })).toBeTruthy()
    expect(screen.queryByRole('checkbox', { name: 'users:write' })).toBeNull()
    expect(get).toHaveBeenCalledWith('/me/api-keys/scopes')
  })

  it('lists existing keys and revokes one after confirming', async () => {
    signedInAs('staff', true)
    keys = [KEY]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await section()

    expect(await screen.findByText('my script')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Revoke' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Revoke' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/api-keys/k-1'))
  })

  it('with a limit, starts at the longest allowed date and will not create without one', async () => {
    signedInAs('staff', true, 2)
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { id: 'k-2', name: 'ci', token: 'GHD_secret' } } as never)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()
    const date = screen.getByLabelText(/expires/i) as HTMLInputElement
    expect(date.value).toBe(maxExpiryDate(2))

    await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    const create = screen.getByRole('button', { name: 'Create key' }) as HTMLButtonElement
    expect(create.disabled).toBe(false)

    await userEvent.clear(date)
    expect(create.disabled).toBe(true)
    expect(post).not.toHaveBeenCalled()
  })

  it('with a limit, will not create a key dated past it', async () => {
    signedInAs('staff', true, 2)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()
    await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    const date = screen.getByLabelText(/expires/i) as HTMLInputElement
    await userEvent.clear(date)
    await userEvent.type(date, '2099-01-01')
    expect((screen.getByRole('button', { name: 'Create key' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('marks a key with no expiry as longer than the limit', async () => {
    signedInAs('staff', true, 2)
    keys = [{ ...KEY, beyond_limit: true }, { ...KEY, id: 'k-9', name: 'fine', expires_at: '2027-01-01T00:00:00Z', beyond_limit: false }]
    renderWithQuery(<AccountPage />)
    await section()
    const row = (await screen.findByText('my script')).closest('tr')!
    expect(row.textContent).toMatch(/No expiry \(longer than the current limit\)/)
    expect((await screen.findByText('fine')).closest('tr')!.textContent).not.toMatch(/longer than the current limit/)
  })

  it('marks a key dated past a lowered limit', async () => {
    signedInAs('staff', true, 1)
    keys = [{ ...KEY, expires_at: '2030-01-01T00:00:00Z', beyond_limit: true }]
    renderWithQuery(<AccountPage />)
    await section()
    const row = (await screen.findByText('my script')).closest('tr')!
    expect(row.textContent).toMatch(/longer than the current limit/)
    expect(row.textContent).not.toMatch(/No expiry/)
  })

  it('says who issued a key that an administrator issued for the person', async () => {
    signedInAs('staff', false)
    keys = [{ ...KEY, created_by: 'someone-else' }]
    renderWithQuery(<AccountPage />)
    await section()
    expect(await screen.findByText(/issued for you by an administrator/i)).toBeTruthy()
  })

  it('shows staff who may not create keys the list, a reason, and no form', async () => {
    signedInAs('staff', false)
    keys = [{ ...KEY, created_by: 'someone-else' }]
    renderWithQuery(<AccountPage />)
    await section()
    expect(await screen.findByText(/has not allowed staff to create/i)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Create key' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Revoke' })).toBeTruthy()
  })

  it('shows staff who may not create keys and have none no section at all', async () => {
    signedInAs('staff', false)
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    await waitFor(() => expect(get).toHaveBeenCalledWith('/me/api-keys'))
    expect(screen.queryByRole('heading', { name: 'API keys' })).toBeNull()
  })

  it('is shown to an administrator', async () => {
    signedInAs('admin', true)
    renderWithQuery(<AccountPage />)
    expect(await section()).toBeTruthy()
  })

  it('shows a requester with no keys nothing, though it asks the server', async () => {
    signedInAs('user', false)
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    await waitFor(() => expect(get).toHaveBeenCalledWith('/me/api-keys'))
    expect(screen.queryByRole('heading', { name: 'API keys' })).toBeNull()
  })

  it('shows a requester who still holds a key the list and Revoke, and no form', async () => {
    signedInAs('user', false)
    keys = [KEY]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<AccountPage />)
    await section()
    expect(await screen.findByText('my script')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Create key' })).toBeNull()
    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    expect(screen.queryByText(/what a key can't do/i)).toBeNull()
    expect(screen.getByText(/your account cannot create api keys/i)).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: 'Revoke' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Revoke' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/api-keys/k-1'))
  })
})

// A key is a narrower credential than the person who owns it, and no
// scope lifts that, so the person minting one is told before choosing scopes.
describe('what a key cannot do', () => {
  it('is listed in the create form, above the scopes', async () => {
    signedInAs('admin', true)
    renderWithQuery(<AccountPage />)
    await section()
    await openKeyForm()
    const heading = await screen.findByRole('heading', { name: "What a key can't do" })
    const list = heading.parentElement!.querySelector('ul')!
    const items = Array.from(list.querySelectorAll('li')).map((li) => li.textContent)
    expect(items).toEqual([
      'sign in',
      'change a password, a second factor or a passkey',
      'create keys, OAuth clients or webhooks',
      'change any setting or the sign-in providers',
      'create or change users, group membership or group scopes',
      'follow tickets or choose followers',
      'look people up (/users/lookup)',
      'delete OAuth clients',
      "re-check a file's reputation",
    ])
    // DESIGN: "the person minting a key sees them before choosing scopes". The
    // scope list is the checkbox for a scope the server offered, so the limits
    // must come first in the document.
    const scope = await screen.findByRole('checkbox', { name: 'tickets:read' })
    expect(heading.compareDocumentPosition(scope) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('is not shown where there is no form', async () => {
    signedInAs('staff', false)
    keys = [KEY]
    renderWithQuery(<AccountPage />)
    await section()
    expect(screen.queryByRole('heading', { name: "What a key can't do" })).toBeNull()
  })
})
