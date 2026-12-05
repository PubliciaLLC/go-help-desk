import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { MCPConnectionsSection } from './MCPConnectionsSection'

// The section on its own: what the switch shows for a setting never saved, when
// it is disabled, and what the list editor writes. The page test
// (settings-mcp-connections.test.tsx) drives it through the whole page.

function draftOf(stored: Record<string, unknown>, fns: { setBool?: ReturnType<typeof vi.fn>; setStrArr?: ReturnType<typeof vi.fn> } = {}): SettingsDraft {
  return {
    has: (k: string) => k in stored,
    bool: (k: string) => stored[k] === true,
    strArr: (k: string) => (Array.isArray(stored[k]) ? (stored[k] as string[]) : []),
    setBool: fns.setBool ?? vi.fn(),
    setStrArr: fns.setStrArr ?? vi.fn(),
  } as unknown as SettingsDraft
}

const NAME = 'Let people connect AI assistants with their own account'

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { step_up: [], server_kept: [], connections_base_url: { usable: true, reason: '' } } } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('MCPConnectionsSection', () => {
  it('reads off when the setting has never been saved', () => {
    renderWithQuery(<MCPConnectionsSection draft={draftOf({})} />)
    expect(screen.getByRole('switch', { name: NAME }).getAttribute('aria-checked')).toBe('false')
  })

  it('writes the opposite of what it shows, under the setting key', async () => {
    const setBool = vi.fn()
    renderWithQuery(<MCPConnectionsSection draft={draftOf({}, { setBool })} />)
    await userEvent.click(screen.getByRole('switch', { name: NAME }))
    expect(setBool).toHaveBeenCalledWith('mcp_connections_enabled', true)
  })

  it('writes the whole list under its key when an entry is added', async () => {
    const setStrArr = vi.fn()
    renderWithQuery(<MCPConnectionsSection draft={draftOf({ mcp_connection_redirect_hosts: ['claude.ai'] }, { setStrArr })} />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Add a place an app may return to' }), 'chatgpt.com')
    await userEvent.click(screen.getByRole('button', { name: 'Add to the list' }))
    expect(setStrArr).toHaveBeenCalledWith('mcp_connection_redirect_hosts', ['claude.ai', 'chatgpt.com'])
  })

  it('writes nothing for an entry it refuses', async () => {
    const setStrArr = vi.fn()
    renderWithQuery(<MCPConnectionsSection draft={draftOf({}, { setStrArr })} />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Add a place an app may return to' }), 'http://claude.ai/cb')
    await userEvent.click(screen.getByRole('button', { name: 'Add to the list' }))
    expect(setStrArr).not.toHaveBeenCalled()
    expect(screen.getByRole('alert').textContent).toMatch(/https/)
  })
})
