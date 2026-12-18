import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { MCPSection } from './MCPSection'

// The one switch of Authentication -> AI assistants (MCP). The page test
// (settings-mcp-enabled.test.tsx) drives it through the whole page; this one
// holds the section's own rules: what it shows for a setting never saved, what
// it shows for a stored value, and what a click writes.

function draftOf(stored: Record<string, unknown>, setBool = vi.fn()): SettingsDraft {
  return {
    has: (k: string) => k in stored,
    bool: (k: string) => stored[k] === true,
    setBool,
  } as unknown as SettingsDraft
}

const NAME = 'AI assistants may use this help desk'

// The row asks the server which settings need a fresh sign-in (the lock icon):
// none of them for this one.
beforeEach(() => {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(api, 'get').mockResolvedValue({ data: { step_up: [], session: [], server: [] } } as any)
})
afterEach(() => vi.restoreAllMocks())

describe('MCPSection', () => {
  it('reads on when the setting has never been saved, as the server does', () => {
    renderWithQuery(<MCPSection draft={draftOf({})} />)
    expect(screen.getByRole('switch', { name: NAME }).getAttribute('aria-checked')).toBe('true')
  })

  it('reads on when stored on', () => {
    renderWithQuery(<MCPSection draft={draftOf({ mcp_enabled: true })} />)
    expect(screen.getByRole('switch', { name: NAME }).getAttribute('aria-checked')).toBe('true')
  })

  it('reads off when stored off', () => {
    renderWithQuery(<MCPSection draft={draftOf({ mcp_enabled: false })} />)
    expect(screen.getByRole('switch', { name: NAME }).getAttribute('aria-checked')).toBe('false')
  })

  it('writes the opposite of what it shows, under the setting key', async () => {
    const setBool = vi.fn()
    renderWithQuery(<MCPSection draft={draftOf({}, setBool)} />)
    await userEvent.click(screen.getByRole('switch', { name: NAME }))
    expect(setBool).toHaveBeenCalledWith('mcp_enabled', false)
  })

  it('says that turning it off revokes nothing and answers 404', () => {
    renderWithQuery(<MCPSection draft={draftOf({})} />)
    expect(screen.getByText(/Turning it off revokes nothing/)).toBeTruthy()
    expect(screen.getByText(/answered 404/)).toBeTruthy()
  })
})
