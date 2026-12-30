import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'

// A server fault or a lost connection is not a dead link. Saying it is sends the
// guest to /track, and the new link replaces the working one they hold.

const m = vi.hoisted(() => ({ getGuestTicket: vi.fn(), listGuestCCs: vi.fn(), resendGuestLink: vi.fn() }))
vi.mock('@/api/guest', async (orig) => ({ ...(await orig<typeof import('@/api/guest')>()), ...m }))

import { GuestTicketViewPage } from './GuestTicketViewPage'
import { GuestTrackPage } from './GuestTrackPage'
import { GuestLinkInvalid } from '@/api/guest'

const TICKET = {
  tracking_number: 'GHD-2026-000042', subject: 'Printer jammed', description: 'again', description_format: 'plain',
  status: 'In Progress', created_at: '2026-09-20T10:00:00Z', replies: [],
}

beforeEach(() => {
  m.getGuestTicket.mockReset()
  m.listGuestCCs.mockReset().mockResolvedValue({ ccs: [], total: 0 })
  m.resendGuestLink.mockReset().mockResolvedValue(undefined)
  window.location.hash = '#some-token'
})

describe('the guest page when the ticket cannot be read', () => {
  it('does not call the link dead or offer a new one, and Try again opens the ticket', async () => {
    m.getGuestTicket.mockRejectedValueOnce(new Error('503')).mockResolvedValue(TICKET)
    renderWithQuery(<GuestTicketViewPage />)

    const again = await screen.findByRole('button', { name: 'Try again' })
    expect(document.body.textContent).not.toMatch(/no longer works/)
    expect(screen.queryByRole('link', { name: 'request a new link' })).toBeNull()

    await userEvent.click(again)
    expect(await screen.findByText('Printer jammed')).toBeTruthy()
  })

  it('keeps the ticket on screen when a later refresh fails, and says so', async () => {
    m.getGuestTicket.mockResolvedValueOnce(TICKET).mockRejectedValue(new Error('503'))
    const { queryClient } = renderWithQuery(<GuestTicketViewPage />)
    await screen.findByText('Printer jammed')

    await queryClient.invalidateQueries({ queryKey: ['guest-ticket'] })
    expect(await screen.findByText(/could not be refreshed/)).toBeTruthy()
    expect(screen.getByText('Printer jammed')).toBeTruthy()
  })

  it('still shows the dead-link card when a refresh is refused', async () => {
    m.getGuestTicket.mockResolvedValueOnce(TICKET).mockRejectedValue(new GuestLinkInvalid())
    const { queryClient } = renderWithQuery(<GuestTicketViewPage />)
    await screen.findByText('Printer jammed')

    await queryClient.invalidateQueries({ queryKey: ['guest-ticket'] })
    expect(await screen.findByText('This link no longer works')).toBeTruthy()
  })
})

describe('a closed ticket opened by a copy', () => {
  it('offers no follow-up, which the server would refuse', async () => {
    m.getGuestTicket.mockResolvedValue({ ...TICKET, status: 'Closed' })
    m.listGuestCCs.mockResolvedValue({ ccs: [{ id: 'c1', self: true, access: 'reply' }], total: 1 })
    renderWithQuery(<GuestTicketViewPage />)

    await screen.findByText('You were copied on this ticket')
    expect(screen.queryByRole('button', { name: 'Create follow-up' })).toBeNull()
    expect(screen.getByRole('note').textContent).not.toMatch(/follow-up/)
  })
})

describe('the /track confirmation', () => {
  it('does not claim the ticket is open or that older links have stopped', async () => {
    renderWithQuery(<GuestTrackPage />)
    await userEvent.type(screen.getByLabelText('Tracking number'), 'GHD-2026-000042')
    await userEvent.type(screen.getByLabelText('Email address'), 'a@b.test')
    await userEvent.click(screen.getByRole('button', { name: 'Send me a link' }))

    await waitFor(() => expect(document.body.textContent).toMatch(/If those details match a ticket/))
    expect(document.body.textContent).not.toMatch(/has stopped working/)
  })
})
