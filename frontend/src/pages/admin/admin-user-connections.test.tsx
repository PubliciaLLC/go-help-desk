import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { AdminConnectionView } from '@/api/types'

// Admin -> Users -> a person -> Connected apps (H6): the person's connections,
// with each app's software id and version, a way to see what one did, and
// Disconnect one / all. Every delete is step-up: the API client's interceptor
// asks for the proof (reauth_required) and sends the call again; a proof that
// does not come leaves the dialog open with the server's reason.

const USER = '33333333-3333-4333-8333-333333333333'
const G1 = '11111111-1111-4111-8111-111111111111'
const G2 = '22222222-2222-4222-8222-222222222222'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: `/admin/users/${'33333333-3333-4333-8333-333333333333'}` } }),
  useNavigate: () => vi.fn(),
  useParams: () => ({ id: '33333333-3333-4333-8333-333333333333' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, children, ...rest }: any) => (
    <a href={`${to}${search ? `?${new URLSearchParams(search)}` : ''}`} {...rest}>{children}</a>
  ),
}))

import { UserDetailPage } from './UserDetailPage'

function view(over: Partial<AdminConnectionView> = {}): AdminConnectionView {
  return {
    id: G1, client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' }, scopes: ['tickets:read'],
    created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
    app_id: '44444444-4444-4444-8444-444444444444', software_id: 'claude-desktop', software_version: '1.4.2',
    ...over,
  }
}

let list: AdminConnectionView[]
let service = false

beforeEach(() => {
  list = [view()]
  service = false
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'An Admin', role: 'admin', mfa_enabled: true,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/admin/users/${USER}`) {
      return Promise.resolve({
        data: {
          id: USER, email: 'someone@example.com', display_name: 'Someone', role: 'staff', disabled: false,
          mfa_enabled: false, has_password: true, auth_type: 'local', groups: [], service_account: service,
          created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
        },
      })
    }
    if (url === `/admin/users/${USER}/connections`) return Promise.resolve({ data: list })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

const card = async () => (await screen.findByRole('heading', { name: 'Connected apps' })).closest('div.rounded-lg')! as HTMLElement

describe('the card', () => {
  it('lists each connection with the app, its software and a link to what it did', async () => {
    renderWithQuery(<UserDetailPage />)
    const c = within(await card())
    const row = (await c.findByText('Claude')).closest('li')!
    expect(row.textContent).toContain('claude.ai')
    expect(row.textContent).toContain('Read only')
    expect(row.textContent).toContain('claude-desktop')
    expect(row.textContent).toContain('1.4.2')
    expect(within(row).getByRole('link', { name: /show what this connection did/i }).getAttribute('href')).toBe(`/admin/audit?credential_id=${G1}`)
  })

  it('shows what an app called itself as text', async () => {
    list = [view({ client_name: '<img src=x onerror=alert(1)>', software_id: '<b>x</b>' })]
    renderWithQuery(<UserDetailPage />)
    const el = await card()
    await within(el).findByText(/onerror=alert/)
    expect(el.querySelector('img')).toBeNull()
    expect(el.querySelector('b')).toBeNull()
  })

  it('says so when there are none, and offers no Disconnect all', async () => {
    list = []
    renderWithQuery(<UserDetailPage />)
    const c = within(await card())
    expect(await c.findByText('No apps are connected.')).toBeTruthy()
    expect(c.queryByRole('button', { name: /Disconnect all/ })).toBeNull()
  })

  it('says that recovery ends the apps by itself', async () => {
    renderWithQuery(<UserDetailPage />)
    expect((await card()).textContent).toMatch(/Disabling, deleting or changing the role of an account, and resetting its password or second factor, disconnect every app/)
  })

  it('is not on a service account, which cannot approve an app', async () => {
    service = true
    renderWithQuery(<UserDetailPage />)
    await screen.findByText('Someone')
    expect(screen.queryByRole('heading', { name: 'Connected apps' })).toBeNull()
    expect(api.get).not.toHaveBeenCalledWith(`/admin/users/${USER}/connections`)
  })
})

describe('Disconnect', () => {
  it('asks, then ends that one connection, and reads the list again', async () => {
    list = [view(), view({ id: G2, client_name: 'Inspector' })]
    const del = vi.spyOn(api, 'delete').mockImplementation((async () => {
      list = list.filter((c) => c.id !== G1)
      return { data: undefined }
    }) as never)
    renderWithQuery(<UserDetailPage />)
    const c = within(await card())
    await userEvent.click(await c.findByRole('button', { name: 'Disconnect Claude' }))
    const dialog = await screen.findByRole('dialog')
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/admin/users/${USER}/connections/${G1}`))
    await waitFor(() => expect(c.queryByText('Claude')).toBeNull())
    expect(c.getByText('Inspector')).toBeTruthy()
  })

  it('a refused proof leaves the dialog open with the reason, and the connection in place', async () => {
    vi.spyOn(api, 'delete').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 403, data: { error: { code: 'reauth_required', message: 'Confirm it is you first.' } } },
    }))
    renderWithQuery(<UserDetailPage />)
    const c = within(await card())
    await userEvent.click(await c.findByRole('button', { name: 'Disconnect Claude' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Confirm it is you first.')
    expect(c.getByText('Claude')).toBeTruthy()
  })

  it('cancel ends nothing', async () => {
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<UserDetailPage />)
    await userEvent.click(await within(await card()).findByRole('button', { name: 'Disconnect Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    expect(del).not.toHaveBeenCalled()
  })
})

describe('Disconnect all', () => {
  it('says how many and whose, asks, then ends every connection of this person', async () => {
    list = [view(), view({ id: G2, client_name: 'Inspector' })]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 2 } } as never)
    renderWithQuery(<UserDetailPage />)
    await userEvent.click(await within(await card()).findByRole('button', { name: 'Disconnect all apps' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toMatch(/all 2 apps of Someone/)
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect all' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith(`/admin/users/${USER}/connections`))
  })
})
