import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'

// The guest's token arrives in the URL fragment and must not stay in the address
// bar or in history. window.location is the real one here: guest-cc-link.test.tsx
// replaces it with a stub, which cannot see the change.

const m = vi.hoisted(() => ({ getGuestTicket: vi.fn(), listGuestCCs: vi.fn(), getSiteConfig: vi.fn() }))

vi.mock('@/api/guest', async (orig) => ({
  ...(await orig<typeof import('@/api/guest')>()),
  getGuestTicket: m.getGuestTicket,
  listGuestCCs: m.listGuestCCs,
}))
vi.mock('@/api/admin', async (orig) => ({
  ...(await orig<typeof import('@/api/admin')>()),
  getSiteConfig: m.getSiteConfig,
}))

import { GuestTicketViewPage } from './GuestTicketViewPage'

beforeEach(() => {
  m.getGuestTicket.mockResolvedValue({
    tracking_number: 'GHD-2026-000042', subject: 'Printer jammed', description: 'again', status: 'In Progress',
    created_at: '2026-09-20T10:00:00Z', updated_at: '2026-09-20T10:00:00Z', replies: [],
  })
  m.listGuestCCs.mockResolvedValue([])
  m.getSiteConfig.mockResolvedValue({})
  window.history.replaceState(null, '', '/g#guest-token')
})
afterEach(() => window.history.replaceState(null, '', '/'))

it('takes the token out of the address and history, and still opens the ticket with it', async () => {
  const entries = window.history.length
  renderWithQuery(<GuestTicketViewPage />)

  expect(await screen.findByText('Printer jammed')).toBeTruthy()
  expect(m.getGuestTicket).toHaveBeenCalledWith('guest-token')
  expect(window.location.href).toBe(`${window.location.origin}/g`)
  // Replaced, not pushed: a second entry would leave the token one Back away.
  expect(window.history.length).toBe(entries)
})
