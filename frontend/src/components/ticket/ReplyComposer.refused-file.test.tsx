import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { ReplyComposer } from './ReplyComposer'
import * as ticketsApi from '@/api/tickets'
import * as authApi from '@/api/auth'
import type { User } from '@/api/types'

// The reply is saved first and the files after it. A refused file's reason was
// cleared with the list after 1.5 seconds, so the file looked sent.

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="draft" value={p.value} onChange={(e) => p.onChange(e.target.value)} />
  ),
}))

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listTicketCannedResponses').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'addReply').mockResolvedValue({} as never)
  vi.spyOn(authApi, 'getMe').mockResolvedValue({} as User)
})

const refusal = () => ({ isAxiosError: true, response: { status: 415, data: { error: { message: 'file type not allowed' } } } })

function send(container: HTMLElement, files: File[]) {
  fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files } })
  fireEvent.change(screen.getByLabelText('draft'), { target: { value: 'see attached' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save entry' }))
}

describe('a file the server refuses after the reply is saved', () => {
  it('is still named, with the reason, once the file list has cleared', async () => {
    vi.spyOn(ticketsApi, 'uploadAttachment').mockRejectedValueOnce(refusal()).mockResolvedValue({} as never)
    const { container } = renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin />)
    send(container, [new File(['x'], 'evidence.txt'), new File(['x'], 'fine.txt')])

    await screen.findByText('Done')
    await waitFor(() => expect(screen.queryByText('Done')).toBeNull(), { timeout: 4000 })
    expect(screen.getAllByRole('alert').map((a) => a.textContent)).toEqual(['evidence.txt was not attached: file type not allowed'])

    // The next save starts clean.
    fireEvent.change(screen.getByLabelText('draft'), { target: { value: 'again' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save entry' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('does not lend its result to another file of the same name', async () => {
    vi.spyOn(ticketsApi, 'uploadAttachment').mockRejectedValueOnce(refusal()).mockResolvedValue({} as never)
    const { container } = renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin />)
    send(container, [new File(['x'], 'log.txt'), new File(['y'], 'log.txt')])

    expect(await screen.findByText('Done')).toBeTruthy()
    expect(screen.getByText('file type not allowed')).toBeTruthy()
  })
})
