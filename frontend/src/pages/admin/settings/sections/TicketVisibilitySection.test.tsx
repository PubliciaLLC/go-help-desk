import { afterEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { TicketVisibilitySection } from './TicketVisibilitySection'

afterEach(() => vi.restoreAllMocks())

it.each([false, true])('shows ticket_scope_enforced=%s and writes the opposite under that key', async (stored) => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { step_up: [] } } as never)
  const setBool = vi.fn()
  const draft = { bool: (k: string) => k === 'ticket_scope_enforced' && stored, setBool } as unknown as SettingsDraft
  renderWithQuery(<TicketVisibilitySection draft={draft} />)

  const toggle = screen.getByRole('switch', { name: 'Limit staff to their group scope' })
  expect(toggle.getAttribute('aria-checked')).toBe(String(stored))
  await userEvent.click(toggle)
  expect(setBool).toHaveBeenCalledWith('ticket_scope_enforced', !stored)
})
