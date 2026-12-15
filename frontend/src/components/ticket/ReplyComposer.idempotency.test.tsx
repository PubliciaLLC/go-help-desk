import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axios from 'axios'
import { renderWithQuery } from '@/test/render'
import { ReplyComposer } from './ReplyComposer'
import * as ticketsApi from '@/api/tickets'

// B2: the reply box sends an Idempotency-Key as the fifth argument of addReply.
// A resubmit of the same reply reuses it, a changed reply gets a new one, a
// success renews it.

let add: ReturnType<typeof vi.spyOn>

function unknownOutcome() {
  return Object.assign(new axios.AxiosError('Request failed with status code 500'), {
    response: {
      status: 500,
      data: { error: { code: 'outcome_unknown', message: 'The change may have been saved.' } },
    },
  })
}

beforeEach(() => {
  vi.restoreAllMocks()
  vi.spyOn(ticketsApi, 'listTicketCannedResponses').mockResolvedValue([])
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  add = vi.spyOn(ticketsApi, 'addReply').mockResolvedValue({} as any)
})

async function typeReply(user: ReturnType<typeof userEvent.setup>, text: string) {
  await waitFor(() => expect(document.querySelector('[contenteditable="true"]')).not.toBeNull())
  await user.click(screen.getByRole('button', { name: /switch to plain editor/i }))
  await user.type(screen.getByRole('textbox'), text)
}

const send = () => screen.getByRole('button', { name: 'Send reply' })
const keyOf = (n: number) => add.mock.calls[n][4] as string | undefined

describe('the reply box and its Idempotency-Key', () => {
  it('sends a key the server accepts', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin={false} />)
    await typeReply(user, 'hello')
    await user.click(send())

    await waitFor(() => expect(add).toHaveBeenCalledTimes(1))
    expect(keyOf(0)).toMatch(/^[\x21-\x7E]{1,128}$/)
  })

  it('a resubmit after a failure reuses the key', async () => {
    add.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin={false} />)
    await typeReply(user, 'hello')
    await user.click(send())
    await screen.findByRole('alert')
    await user.click(send())

    await waitFor(() => expect(add).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBe(keyOf(0))
  })

  it('editing the reply after a failure makes it a new request with a new key', async () => {
    add.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin={false} />)
    await typeReply(user, 'hello')
    await user.click(send())
    await screen.findByRole('alert')
    await user.type(screen.getByRole('textbox'), ' there')
    await user.click(send())

    await waitFor(() => expect(add).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBeTruthy()
    expect(keyOf(1)).not.toBe(keyOf(0))
  })

  it('a success renews the key, so the same words sent again are a new reply', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin={false} />)
    await typeReply(user, 'ok')
    await user.click(send())
    await waitFor(() => expect(add).toHaveBeenCalledTimes(1))
    await waitFor(() => expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe(''))
    await user.type(screen.getByRole('textbox'), 'ok')
    await user.click(send())

    await waitFor(() => expect(add).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBeTruthy()
    expect(keyOf(1)).not.toBe(keyOf(0))
  })

  it('outcome_unknown says it will not be sent twice', async () => {
    add.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin={false} />)
    await typeReply(user, 'hello')
    await user.click(send())

    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toBe('We could not confirm this was saved. Try again: it will not be sent twice.')
  })
})
