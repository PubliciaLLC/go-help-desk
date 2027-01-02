import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { ReplyComposer } from './ReplyComposer'
import * as ticketsApi from '@/api/tickets'

// G7 r1 (S3): a staff member writing a public reply on a ticket with copies is
// told the copies will be emailed it. The note is absent for an internal note,
// when the customer email is unticked, and when there are no copies.

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void; placeholder?: string; disabled?: boolean }) => (
    <textarea value={p.value} onChange={(e) => p.onChange(e.target.value)} placeholder={p.placeholder} disabled={p.disabled} />
  ),
}))

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listTicketCannedResponses').mockResolvedValue([])
})

const NOTE = /will be emailed this reply/

describe('the composer note for copies', () => {
  it('says how many people will be emailed a public reply', () => {
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin copyCount={2} />)
    expect(screen.getByText('2 people are copied on this ticket and will be emailed this reply.')).toBeTruthy()
  })

  it('uses the singular for one copy', () => {
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin copyCount={1} />)
    expect(screen.getByText('1 person is copied on this ticket and will be emailed this reply.')).toBeTruthy()
  })

  it('is absent for an internal note', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin copyCount={2} />)
    await user.click(screen.getByRole('checkbox', { name: /internal note/i }))
    expect(screen.queryByText(NOTE)).toBeNull()
  })

  it('is absent when the customer email is unticked', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin copyCount={2} />)
    await user.click(screen.getByRole('checkbox', { name: /send ticket update email/i }))
    expect(screen.queryByText(NOTE)).toBeNull()
  })

  it('is absent when there are no copies, and for a requester', () => {
    const { unmount } = renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin copyCount={0} />)
    expect(screen.queryByText(NOTE)).toBeNull()
    unmount()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin={false} copyCount={2} />)
    expect(screen.queryByText(NOTE)).toBeNull()
  })
})
