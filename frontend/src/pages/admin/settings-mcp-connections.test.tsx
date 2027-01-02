import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { cleanup, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { AdminConnectionView } from '@/api/types'

// Authentication -> AI assistant connections: the switch, the list of
// places an app may return to, the view of every connection grouped by app with
// "Disconnect everyone from this app", and the question asked when the switch
// is turned off. Saving the settings is step-up: the API client's
// interceptor asks for the proof. The deletes never ask.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, params, children, ...rest }: any) => (
    <a href={String(to).replace('$id', params?.id ?? '')} {...rest}>{children}</a>
  ),
}))

import { MCPSettingsPage, ConnectedAppsPage } from './settings/AuthenticationSettingsPage'

const APP1 = '11111111-1111-4111-8111-111111111111'
const APP2 = '22222222-2222-4222-8222-222222222222'
const U1 = '33333333-3333-4333-8333-333333333333'
const U2 = '44444444-4444-4444-8444-444444444444'

function conn(i: number, over: Partial<AdminConnectionView> = {}): AdminConnectionView {
  return {
    id: `00000000-0000-4000-8000-${String(i).padStart(12, '0')}`,
    client_name: 'Claude', redirect: { kind: 'web', host: 'claude.ai' }, scopes: ['tickets:read'],
    created_at: '2026-01-02T10:00:00Z', expires_at: '2026-04-02T10:00:00Z', last_used_at: null,
    app_id: APP1, software_id: null, software_version: null,
    owner: { id: U1, display_name: 'Rita Reporter', email: 'rita@example.com', role: 'user' },
    ...over,
  }
}

let settings: Record<string, unknown>
let policy: Record<string, unknown>
let all: AdminConnectionView[]
let countFails: boolean

beforeEach(() => {
  settings = { mcp_connections_enabled: true }
  policy = { step_up: ['mcp_connections_enabled', 'mcp_connection_redirect_hosts'], server_kept: [], connections_base_url: { usable: true, reason: '' } }
  all = []
  countFails = false
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string, cfg?: { params?: { limit?: number; offset?: number; client?: string } }) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/settings/policy') return Promise.resolve({ data: policy })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    if (url === '/admin/connections') {
      const p = cfg?.params ?? {}
      if (p.limit === 1 && countFails) return Promise.reject(Object.assign(new Error('x'), { isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'no count' } } } }))
      const off = p.offset ?? 0
      const lim = p.limit ?? 100
      return Promise.resolve({ data: all.slice(off, off + lim), headers: { 'x-total-count': String(all.length) } })
    }
    return Promise.resolve({ data: [] })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

async function render() {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as any)
  renderWithQuery(<MCPSettingsPage />)
  await screen.findByRole('heading', { name: 'Authentication' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
  await screen.findByRole('switch', { name: SWITCH })
  return patch
}

// The Connected Apps tab (#885): its own address, no switch.
async function renderOrg() {
  renderWithQuery(<ConnectedAppsPage />)
  await screen.findByRole('heading', { level: 2, name: 'Connected apps across the help desk' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
}

const SWITCH = 'Let people connect AI assistants with their own account'
const toggle = () => screen.getByRole('switch', { name: SWITCH }) as HTMLButtonElement
const save = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!
const connectionsSection = () => screen.getByRole('heading', { level: 2, name: 'AI assistant connections' }).parentElement!

describe('the switch', () => {
  it('is a section of its own, after AI assistants (MCP), and says what it does', async () => {
    await render()
    const text = connectionsSection().textContent ?? ''
    expect(text).toContain('People approve each assistant in the browser.')
    expect(text).toContain('The assistant acts as them, can only use MCP, and can be disconnected from their Account page.')
    expect(text).toContain('API keys are not involved.')
  })

  it('is off when it has never been saved: an upgrade turns nothing on', async () => {
    settings = {}
    await render()
    expect(toggle().getAttribute('aria-checked')).toBe('false')
  })

  it('reads on when stored on, and off when stored off', async () => {
    await render()
    expect(toggle().getAttribute('aria-checked')).toBe('true')
    cleanup()
    settings = { mcp_connections_enabled: false }
    await render()
    expect(toggle().getAttribute('aria-checked')).toBe('false')
  })

  it('saves true, alone and as a boolean, when it is turned on', async () => {
    settings = { mcp_connections_enabled: false }
    const patch = await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connections_enabled: true })
  })

  it('has the lock that says saving it asks for a fresh proof', async () => {
    await render()
    const row = toggle().closest('div.flex')!
    expect(within(row.parentElement!).getAllByRole('img', { name: /confirm it's you/i }).length).toBeGreaterThan(0)
  })

  it('is disabled, with the reason, while BASE_URL is not one an assistant can be sent to', async () => {
    settings = { mcp_connections_enabled: false }
    policy = { ...policy, connections_base_url: { usable: false, reason: 'BASE_URL must use https: plain http is accepted only for localhost' } }
    await render()
    expect(toggle().disabled).toBe(true)
    const reason = within(connectionsSection()).getByText(/BASE_URL must use https: plain http is accepted only for localhost/)
    expect(toggle().getAttribute('aria-describedby')).toBe(reason.id)
  })

  it('is disabled, with the reason, while AI assistants (MCP) is off', async () => {
    settings = { mcp_connections_enabled: false, mcp_enabled: false }
    await render()
    expect(toggle().disabled).toBe(true)
    expect(within(connectionsSection()).getByText(/Turn on .AI assistants may use this help desk. above first/)).toBeTruthy()
  })

  it('can be turned on when MCP is on by turning it on in the same draft', async () => {
    settings = { mcp_connections_enabled: false, mcp_enabled: false }
    await render()
    await userEvent.click(screen.getByRole('switch', { name: 'AI assistants may use this help desk' }))
    expect(toggle().disabled).toBe(false)
  })

  // Switching off is never blocked: that is the way out when BASE_URL changed
  // under an instance that had it on (the security warning says so).
  it('can still be turned off while it is on and BASE_URL is no longer usable', async () => {
    policy = { ...policy, connections_base_url: { usable: false, reason: 'BASE_URL must use https' } }
    const patch = await render()
    expect(toggle().disabled).toBe(false)
    await userEvent.click(toggle())
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connections_enabled: false })
  })

  it('a server that does not send connections_base_url disables nothing', async () => {
    settings = { mcp_connections_enabled: false }
    policy = { step_up: [], server_kept: [] }
    await render()
    expect(toggle().disabled).toBe(false)
  })

  it('a refusal that names BASE_URL is shown where the save was', async () => {
    settings = { mcp_connections_enabled: false }
    const patch = await render()
    patch.mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 400, data: { error: { code: 'https_required', message: 'mcp_connections_enabled cannot be turned on: BASE_URL must use https' } } },
    }))
    await userEvent.click(toggle())
    await userEvent.click(save())
    expect((await screen.findAllByRole('alert')).some((a) => /BASE_URL must use https/.test(a.textContent ?? ''))).toBe(true)
  })
})

describe('the allow-list editor', () => {
  const box = () => screen.getByRole('textbox', { name: 'Add a place an app may return to' }) as HTMLInputElement
  const add = () => screen.getByRole('button', { name: 'Add to the list' })

  it('says that empty means any app, and warns about a host', async () => {
    await render()
    const text = connectionsSection().textContent ?? ''
    expect(text).toContain('Only allow apps that return to')
    expect(text).toMatch(/Empty means any app/)
    expect(text).toContain("A host admits every page on it as a place to return to. Prefer the app's full callback address.")
    expect(text).toMatch(/any port/)
  })

  it('lists what is stored, each with what it admits, as text', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['https://claude.ai/api/mcp/auth_callback', 'chatgpt.com', 'localhost', '<img src=x onerror=1>'] }
    await render()
    const list = within(connectionsSection()).getByRole('list', { name: 'Places an app may return to' })
    const items = within(list).getAllByRole('listitem')
    expect(items).toHaveLength(4)
    expect(items[0].textContent).toContain('This address only')
    expect(items[1].textContent).toContain('Every page on this host, on any port')
    expect(items[2].textContent).toContain('Apps on this computer')
    expect(list.querySelector('img')).toBeNull()
    expect(items[3].textContent).toContain('<img src=x onerror=1>')
  })

  it('adds an entry, and saves the whole list alone', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['claude.ai'] }
    const patch = await render()
    await userEvent.type(box(), 'https://chatgpt.com/connector_platform_oauth_redirect')
    await userEvent.click(add())
    expect(box().value).toBe('')
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connection_redirect_hosts: ['claude.ai', 'https://chatgpt.com/connector_platform_oauth_redirect'] })
  })

  it('adds with Enter, and Enter does not save the page', async () => {
    const patch = await render()
    await userEvent.type(box(), 'claude.ai{Enter}')
    expect(within(connectionsSection()).getByText('claude.ai')).toBeTruthy()
    expect(patch).not.toHaveBeenCalled()
  })

  it('removes an entry', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['claude.ai', 'chatgpt.com'] }
    const patch = await render()
    await userEvent.click(screen.getByRole('button', { name: 'Remove claude.ai' }))
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connection_redirect_hosts: ['chatgpt.com'] })
  })

  it('removing the last entry saves an empty list: any app', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['claude.ai'] }
    const patch = await render()
    await userEvent.click(screen.getByRole('button', { name: 'Remove claude.ai' }))
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connection_redirect_hosts: [] })
  })

  it('refuses an entry the server would, at once, with the reason, and adds nothing', async () => {
    await render()
    await userEvent.type(box(), 'claude.ai:8443')
    await userEvent.click(add())
    expect((await screen.findByRole('alert')).textContent).toMatch(/without a port/)
    expect(within(connectionsSection()).queryAllByRole('listitem')).toHaveLength(0)
    expect(box().value).toBe('claude.ai:8443')
  })

  it('refuses a duplicate, and an empty entry', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['claude.ai'] }
    await render()
    await userEvent.type(box(), 'CLAUDE.AI')
    await userEvent.click(add())
    expect((await screen.findByRole('alert')).textContent).toMatch(/already/)
    await userEvent.clear(box())
    await userEvent.click(add())
    expect(screen.getByRole('alert').textContent).toMatch(/Type something/)
  })

  it('offers the four suggestions, and adds one at a click', async () => {
    const patch = await render()
    const s = within(connectionsSection())
    for (const name of [/Claude \(claude\.ai\)/, /Claude \(claude\.com\)/, /ChatGPT/, /Apps on this computer/]) {
      expect(s.getByRole('button', { name })).toBeTruthy()
    }
    await userEvent.click(s.getByRole('button', { name: /Claude \(claude\.com\)/ }))
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connection_redirect_hosts: ['https://claude.com/api/mcp/auth_callback'] })
  })

  it('a suggestion already in the list is not offered again', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: ['localhost'] }
    await render()
    expect((within(connectionsSection()).getByRole('button', { name: /Apps on this computer/ }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('stops at fifty', async () => {
    settings = { mcp_connections_enabled: true, mcp_connection_redirect_hosts: Array.from({ length: 50 }, (_, i) => `h${i}.example`) }
    await render()
    await userEvent.type(box(), 'one-more.example')
    await userEvent.click(add())
    expect((await screen.findByRole('alert')).textContent).toMatch(/at most 50/)
  })

  it('the lock is on this setting too', async () => {
    await render()
    expect(within(connectionsSection()).getAllByRole('img', { name: /confirm it's you/i }).length).toBe(2)
  })
})

describe('turning the switch off', () => {
  const question = () => screen.findByRole('dialog', { name: /Also disconnect/ })

  it('asks "Also disconnect all N connections?" and, on Yes, ends them all and then saves', async () => {
    all = [conn(1), conn(2), conn(3)]
    const order: string[] = []
    const del = vi.spyOn(api, 'delete').mockImplementation((async () => { order.push('delete'); return { data: { revoked: 3 } } }) as never)
    const patch = await render()
    patch.mockImplementation((async () => { order.push('patch'); return { data: undefined } }) as never)
    await userEvent.click(toggle())
    await userEvent.click(save())
    const dialog = await question()
    expect(dialog.textContent).toContain('Also disconnect all 3 connections?')
    expect(del).not.toHaveBeenCalled()
    expect(patch).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Yes, disconnect all 3' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    // The wide call, with no app named: this is the one place that is meant to be.
    expect(del).toHaveBeenCalledWith('/admin/connections')
    expect(order).toEqual(['delete', 'patch'])
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connections_enabled: false })
  })

  it('on No, saves the switch off and ends nothing', async () => {
    all = [conn(1)]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 0 } } as never)
    const patch = await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    const dialog = await question()
    expect(dialog.textContent).toContain('Also disconnect the 1 connection?')
    await userEvent.click(within(dialog).getByRole('button', { name: 'No, keep them' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(del).not.toHaveBeenCalled()
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connections_enabled: false })
  })

  it('on Cancel, sends nothing at all, and the switch is still waiting to be saved', async () => {
    all = [conn(1), conn(2)]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 0 } } as never)
    const patch = await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    await userEvent.click(within(await question()).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(del).not.toHaveBeenCalled()
    expect(patch).not.toHaveBeenCalled()
    expect(toggle().getAttribute('aria-checked')).toBe('false')
  })

  it('a failed disconnect is said in the dialog, and nothing is saved', async () => {
    all = [conn(1), conn(2)]
    vi.spyOn(api, 'delete').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Could not disconnect.' } } },
    }))
    const patch = await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    const dialog = await question()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Yes, disconnect all 2' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Could not disconnect.')
    expect(patch).not.toHaveBeenCalled()
  })

  it('does not ask when there are none to disconnect', async () => {
    all = []
    const patch = await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('does not ask when the switch is not being turned off', async () => {
    all = [conn(1)]
    const patch = await render()
    await userEvent.type(screen.getByRole('textbox', { name: 'Add a place an app may return to' }), 'claude.ai{Enter}')
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(patch.mock.calls[0][1]).toEqual({ mcp_connection_redirect_hosts: ['claude.ai'] })
  })

  it('does not ask when it was already off and stays off', async () => {
    settings = { mcp_connections_enabled: false }
    all = [conn(1)]
    const patch = await render()
    await userEvent.type(screen.getByRole('textbox', { name: 'Add a place an app may return to' }), 'claude.ai{Enter}')
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks, without a number, when the count cannot be read: not knowing is not "none"', async () => {
    all = [conn(1)]
    countFails = true
    await render()
    await userEvent.click(toggle())
    await userEvent.click(save())
    const dialog = await screen.findByRole('dialog', { name: /Also disconnect all/ })
    expect(dialog.textContent).toContain('Also disconnect all connections?')
    expect(within(dialog).getByRole('button', { name: 'Yes, disconnect all' })).toBeTruthy()
  })
})

describe('connected apps across the help desk', () => {
  const org = async () => (await screen.findByRole('heading', { level: 2, name: 'Connected apps across the help desk' })).parentElement!

  function twoApps() {
    all = [
      conn(1, { last_used_at: new Date(Date.now() - 2 * 86400_000).toISOString() }),
      conn(2, { owner: { id: U2, display_name: 'Sam Staff', email: 'sam@example.com', role: 'staff' }, scopes: ['tickets:read', 'tickets:write'] }),
      conn(3, { app_id: APP2, client_name: 'Inspector', redirect: { kind: 'loopback', host: '127.0.0.1' } }),
    ]
  }

  it('groups connections by app, with the host, the count and the last use', async () => {
    twoApps()
    await renderOrg()
    const o = within(await org())
    const claude = (await o.findByText('Claude')).closest('li')!
    expect(claude.textContent).toContain('claude.ai')
    expect(claude.textContent).toContain('2 connections')
    expect(claude.textContent).toContain('2 days ago')
    const inspector = o.getByText('Inspector').closest('li')!
    expect(inspector.textContent).toContain('an app on this computer')
    expect(inspector.textContent).toContain('1 connection')
    expect(inspector.textContent).not.toContain('1 connections')
  })

  it('lists who holds each connection: name, email and role, linked to the person', async () => {
    twoApps()
    await renderOrg()
    const o = within(await org())
    const claude = (await o.findByText('Claude')).closest('li')!
    const who = within(claude).getByRole('link', { name: /Rita Reporter/ })
    expect(who.getAttribute('href')).toBe(`/admin/users/${U1}`)
    expect(claude.textContent).toContain('rita@example.com')
    expect(claude.textContent).toContain('sam@example.com')
    expect(claude.textContent).toContain('staff')
  })

  it('is there, and ends connections, while the switch is off', async () => {
    settings = { mcp_connections_enabled: false }
    twoApps()
    await renderOrg()
    expect(await within(await org()).findByRole('button', { name: /Disconnect everyone from Claude/ })).toBeTruthy()
  })

  it('"Disconnect everyone from this app" names the app and the count, asks, then sends that app and no other', async () => {
    twoApps()
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 2 } } as never)
    await renderOrg()
    const o = within(await org())
    await userEvent.click(await o.findByRole('button', { name: 'Disconnect everyone from Claude' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toContain('Disconnect everyone from')
    expect(dialog.textContent).toContain('2 connections')
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect everyone' }))
    await waitFor(() => expect(del).toHaveBeenCalledWith('/admin/connections', { params: { client: APP1 } }))
    expect(del).toHaveBeenCalledTimes(1)
  })

  it('cancel sends nothing', async () => {
    twoApps()
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 2 } } as never)
    await renderOrg()
    await userEvent.click(await within(await org()).findByRole('button', { name: 'Disconnect everyone from Claude' }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    expect(del).not.toHaveBeenCalled()
  })

  // The server reads a missing client as every app. A connection it listed with
  // no app id must not be turned into that: there is no button for it, and
  // nothing is sent whatever is clicked.
  it.each([['missing', undefined], ['empty', '']])('an app with an %s id has no "everyone" button, and nothing is sent', async (_name, id) => {
    all = [conn(1, { app_id: id as never }), conn(2, { app_id: id as never, client_name: 'Other' })]
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: { revoked: 0 } } as never)
    await renderOrg()
    const o = within(await org())
    await o.findByText('Claude')
    expect(o.queryByRole('button', { name: /Disconnect everyone/ })).toBeNull()
    expect(o.getAllByText(/no id/i).length).toBe(2)
    expect(del).not.toHaveBeenCalled()
  })

  it('shows what an app called itself as text', async () => {
    all = [conn(1, { client_name: '<img src=x onerror=alert(1)>', redirect: { kind: 'web', host: '<b>x</b>.example' } })]
    await renderOrg()
    const o = await org()
    await within(o).findByText(/onerror=alert/)
    expect(o.querySelector('img')).toBeNull()
    expect(o.querySelector('b')).toBeNull()
  })

  it('a failure is said in the dialog, which stays open', async () => {
    twoApps()
    vi.spyOn(api, 'delete').mockRejectedValue(Object.assign(new Error('x'), {
      isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Could not disconnect.' } } },
    }))
    await renderOrg()
    await userEvent.click(await within(await org()).findByRole('button', { name: 'Disconnect everyone from Claude' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect everyone' }))
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Could not disconnect.')
  })

  it('says so when nothing is connected', async () => {
    await renderOrg()
    expect(await within(await org()).findByText('No apps are connected.')).toBeTruthy()
  })

  it('says a list that cannot be read', async () => {
    vi.mocked(api.get).mockImplementation(((url: string, cfg?: { params?: { limit?: number } }) => {
      if (url === '/admin/connections' && cfg?.params?.limit !== 1) {
        return Promise.reject(Object.assign(new Error('x'), { isAxiosError: true, response: { status: 500, data: { error: { code: 'internal_error', message: 'Not today.' } } } }))
      }
      if (url === '/admin/settings') return Promise.resolve({ data: settings })
      if (url === '/admin/settings/policy') return Promise.resolve({ data: policy })
      return Promise.resolve({ data: url === '/site' ? {} : [] })
    }) as never)
    renderWithQuery(<ConnectedAppsPage />)
    expect((await within(await org()).findByRole('alert')).textContent).toBe('Not today.')
  })

  it('reads on past the first page: counts cover what is loaded, and says so', async () => {
    all = Array.from({ length: 205 }, (_, i) => conn(i + 1))
    await renderOrg()
    const o = within(await org())
    await o.findByText('Claude')
    expect(o.getByText(/Showing 200 of 205 connections/)).toBeTruthy()
    await userEvent.click(o.getByRole('button', { name: 'Show more' }))
    await waitFor(() => expect(o.queryByRole('button', { name: 'Show more' })).toBeNull())
    expect((await o.findByText('Claude')).closest('li')!.textContent).toContain('205 connections')
  })
})
