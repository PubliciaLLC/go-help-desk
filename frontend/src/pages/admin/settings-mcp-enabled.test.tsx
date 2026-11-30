import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// H4: whether /mcp answers at all (Authentication -> AI assistants (MCP)). On
// when the setting has never been saved, so nothing changes on upgrade.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { AuthenticationSettingsPage } from './settings/AuthenticationSettingsPage'

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => vi.restoreAllMocks())

async function render(settings: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as any)
  renderWithQuery(<AuthenticationSettingsPage />)
  await screen.findByRole('heading', { name: 'Authentication' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
  return patch
}

const toggle = () => screen.getByRole('switch', { name: 'AI assistants may use this help desk' }) as HTMLButtonElement
const save = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!

describe('AI assistants (MCP)', () => {
  it('is a section of its own, under its own heading', async () => {
    await render({})
    expect(screen.getByRole('heading', { level: 2, name: 'AI assistants (MCP)' })).toBeTruthy()
  })

  it('is on when it has never been saved, and says what off does', async () => {
    await render({})
    expect(toggle().getAttribute('aria-checked')).toBe('true')
    const section = screen.getByRole('heading', { level: 2, name: 'AI assistants (MCP)' }).parentElement!
    const text = section.textContent ?? ''
    expect(text).toContain('Lets AI assistants and other MCP clients use this help desk at /mcp')
    expect(text).toContain('with the same access as the person or key they sign in with')
    expect(text).toContain('Off: every MCP request is answered 404')
    expect(text).toContain('Turning it off revokes nothing')
    expect(within(section).getByRole('switch')).toBe(toggle())
  })

  it('reads on when stored on and off when stored off', async () => {
    await render({ mcp_enabled: true })
    expect(toggle().getAttribute('aria-checked')).toBe('true')
  })

  it('reads off when stored off', async () => {
    await render({ mcp_enabled: false })
    expect(toggle().getAttribute('aria-checked')).toBe('false')
  })

  it('saves false, alone and as a boolean, when it is turned off from the default', async () => {
    const patch = await render({})
    await userEvent.click(toggle())
    expect(toggle().getAttribute('aria-checked')).toBe('false')
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_enabled: false })
  })

  it('saves true when it is turned back on', async () => {
    const patch = await render({ mcp_enabled: false })
    await userEvent.click(toggle())
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ mcp_enabled: true })
  })

  it('is not sent by a save that did not touch it', async () => {
    const patch = await render({ staff_can_create_api_keys: false })
    await userEvent.click(screen.getByRole('switch', { name: 'Staff may create their own API keys' }))
    await userEvent.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).toEqual({ staff_can_create_api_keys: true })
  })
})
