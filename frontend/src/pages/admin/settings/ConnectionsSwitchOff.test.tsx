import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { useConnectionsSwitchOff } from './ConnectionsSwitchOff'

// The hook on its own: when a save is a switch-off that asks, and when it just
// saves. settings-mcp-connections.test.tsx has the whole page.

function Harness({ draft }: { draft: SettingsDraft }) {
  const s = useConnectionsSwitchOff(draft)
  return (
    <>
      <button onClick={() => void s.save()}>save</button>
      {s.dialog}
    </>
  )
}

function draftOf(stored: boolean | undefined, now: boolean, save = vi.fn()): SettingsDraft {
  return { stored: stored === undefined ? {} : { mcp_connections_enabled: stored }, bool: () => now, save } as unknown as SettingsDraft
}

function mount(draft: SettingsDraft) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  render(<QueryClientProvider client={qc}><Harness draft={draft} /></QueryClientProvider>)
}

afterEach(() => vi.restoreAllMocks())

describe('useConnectionsSwitchOff', () => {
  it.each([
    ['on and staying on', true, true],
    ['off and staying off', false, false],
    ['never saved, turned on', undefined, true],
    ['off, turned on', false, true],
  ])('saves at once when it is %s', async (_n, stored, now) => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '9' } } as never)
    const save = vi.fn()
    mount(draftOf(stored, now, save))
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    expect(save).toHaveBeenCalledTimes(1)
    expect(get).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks when it is on and being turned off with connections to lose, and does not save yet', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [{}], headers: { 'x-total-count': '4' } } as never)
    const save = vi.fn()
    mount(draftOf(true, false, save))
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    expect((await screen.findByRole('dialog')).textContent).toContain('Also disconnect all 4 connections?')
    expect(save).not.toHaveBeenCalled()
  })

  it('saves at once when there is nothing to lose', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: [], headers: { 'x-total-count': '0' } } as never)
    const save = vi.fn()
    mount(draftOf(true, false, save))
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
