import { describe, expect, it, vi, beforeEach } from 'vitest'
import { waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'

// A link's reply is labelled from the viewer's seat: You, The requester, Another
// copy recipient, or Support. "You" is only ever the viewer's own words.

const { getGuestTicket } = vi.hoisted(() => ({ getGuestTicket: vi.fn() }))
vi.mock('@/api/guest', async (orig) => ({
  ...(await orig<typeof import('@/api/guest')>()),
  getGuestTicket,
}))

import { GuestTicketViewPage } from './GuestTicketViewPage'
import { guestReplyLabel } from '@/lib/guestReplyLabel'

function reply(id: string, side: 'you' | 'requester' | 'copy' | 'support') {
  return {
    id,
    body: `body ${id}`,
    body_format: 'plain',
    created_at: '2026-09-21T10:00:00Z',
    from_you: side === 'you',
    side,
  }
}

beforeEach(() => {
  getGuestTicket.mockReset()
  window.location.hash = '#some-token'
})

describe('the labels of a link reply', () => {
  it('reads each side as its own label', () => {
    expect(guestReplyLabel('you')).toBe('You')
    expect(guestReplyLabel('requester')).toBe('The requester')
    expect(guestReplyLabel('copy')).toBe('Another copy recipient')
    expect(guestReplyLabel('support')).toBe('Support')
  })

  it('shows the four labels on the page, one per reply, and no other "You"', async () => {
    getGuestTicket.mockResolvedValue({
      tracking_number: 'GHD-2026-000042',
      subject: 'Printer jammed',
      description: 'again',
      status: 'In Progress',
      created_at: '2026-09-20T10:00:00Z',
      replies: [reply('a', 'you'), reply('b', 'requester'), reply('c', 'copy'), reply('d', 'support')],
    })
    renderWithQuery(<GuestTicketViewPage />)

    await waitFor(() => expect(document.body.textContent).toContain('body d'))
    const labels = Array.from(document.querySelectorAll('p.text-xs')).map((p) => p.textContent ?? '')
    expect(labels.map((t) => t.split(' · ')[0])).toEqual([
      'You',
      'The requester',
      'Another copy recipient',
      'Support',
    ])
  })
})
