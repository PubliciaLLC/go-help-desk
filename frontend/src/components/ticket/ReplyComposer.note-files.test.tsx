import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { ReplyComposer } from './ReplyComposer'
import * as ticketsApi from '@/api/tickets'

// Files belong to the ticket and have no internal flag, so a file sent with an
// internal note is shown to the customer. The form says so beside the picker.

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void; placeholder?: string; disabled?: boolean }) => (
    <textarea value={p.value} onChange={(e) => p.onChange(e.target.value)} placeholder={p.placeholder} disabled={p.disabled} />
  ),
}))

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listTicketCannedResponses').mockResolvedValue([])
})

const WARNING = 'Only the note text is internal. Files you attach can be seen by the customer and by anyone copied on this ticket.'

describe('the file warning on an internal note', () => {
  it('shows only while the note is internal, and leaves the picker usable', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin />)
    expect(screen.queryByText(WARNING)).toBeNull()

    const internal = screen.getByRole('checkbox', { name: /internal note/i })
    await user.click(internal)
    // In a live region that was already there, so a screen reader reads it out.
    expect(screen.getByText(WARNING).closest('[aria-live="polite"]')).not.toBeNull()
    expect(screen.getByRole('button', { name: 'Add files' })).toHaveProperty('disabled', false)

    await user.click(internal)
    expect(screen.queryByText(WARNING)).toBeNull()
  })

  it('shows when the file was chosen before the box was ticked, and keeps the file', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin />)
    await user.upload(
      document.querySelector('input[type="file"]') as HTMLInputElement,
      new File(['x'], 'findings.txt', { type: 'text/plain' }),
    )
    await user.click(screen.getByRole('checkbox', { name: /internal note/i }))

    expect(screen.getByText(WARNING)).toBeTruthy()
    expect(screen.getByText('findings.txt')).toBeTruthy()
  })

  it('is absent where there is no picker', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="tkt-1" isStaffOrAdmin canAttach={false} />)
    await user.click(screen.getByRole('checkbox', { name: /internal note/i }))
    expect(screen.queryByText(WARNING)).toBeNull()
  })
})
