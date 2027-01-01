import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { MCPConnectionsSection } from './MCPConnectionsSection'

function renderList(entries: string[]) {
  const setStrArr = vi.fn()
  const draft = { has: () => false, bool: () => false, strArr: () => entries, setBool: vi.fn(), setStrArr } as unknown as SettingsDraft
  // Inside a form, so that an Enter left to the browser would submit it.
  const submit = vi.fn((e: React.FormEvent) => e.preventDefault())
  renderWithQuery(
    <form onSubmit={submit}>
      <MCPConnectionsSection draft={draft} />
      <button type="submit">page submit</button>
    </form>,
  )
  const box = screen.getByRole('textbox', { name: 'Add a place an app may return to' }) as HTMLInputElement
  return { setStrArr, submit, box }
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { step_up: [] } } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('the redirect allow-list control', () => {
  it('adds on Enter, empties the box and submits nothing', async () => {
    const { setStrArr, submit, box } = renderList([])
    await userEvent.type(box, 'chatgpt.com{Enter}')
    expect(setStrArr).toHaveBeenCalledWith('mcp_connection_redirect_hosts', ['chatgpt.com'])
    expect(box.value).toBe('')
    expect(submit).not.toHaveBeenCalled()
  })

  it('refuses an entry past fifty and keeps what was typed', async () => {
    const full = Array.from({ length: 50 }, (_, i) => `h${i}.example.com`)
    const { setStrArr, box } = renderList(full)
    await userEvent.type(box, 'one-more.example.com{Enter}')
    expect(screen.getByRole('alert').textContent).toBe('The list holds at most 50 entries.')
    expect(setStrArr).not.toHaveBeenCalled()
    expect(box.value).toBe('one-more.example.com')
  })

  it('disables a suggestion that is already listed, whatever its case, and only that one', () => {
    renderList(['HTTPS://claude.ai/api/mcp/auth_callback', 'localhost'])
    const disabled = (name: string) => (screen.getByRole('button', { name }) as HTMLButtonElement).disabled
    expect(disabled('Claude (claude.ai)')).toBe(true)
    expect(disabled('Apps on this computer')).toBe(true)
    expect(disabled('Claude (claude.com)')).toBe(false)
    expect(disabled('ChatGPT')).toBe(false)
  })
})
