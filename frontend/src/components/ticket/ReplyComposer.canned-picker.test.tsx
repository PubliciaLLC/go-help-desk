import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import * as ticketsApi from '@/api/tickets'
import { ReplyComposer } from './ReplyComposer'

const response = (id: string, name: string) => ({ id, name, body: `body of ${name}`, sort_order: 1, created_at: '' })

beforeEach(() => {
  vi.restoreAllMocks()
})

async function openPicker(responses: ReturnType<typeof response>[]) {
  const list = vi.spyOn(ticketsApi, 'listTicketCannedResponses').mockResolvedValue(responses)
  renderWithQuery(<ReplyComposer ticketId="t" isStaffOrAdmin />)
  await waitFor(() => expect(list).toHaveBeenCalled())
  await userEvent.click(screen.getByRole('button', { name: /insert canned response/i }))
  return screen.getByPlaceholderText('Filter by name…')
}

const TWO = [response('1', 'Greeting'), response('2', 'Password reset')]
const picker = () => screen.queryByPlaceholderText('Filter by name…')

describe('the canned response picker', () => {
  it('filters by name, ignoring case, and by name only', async () => {
    const filter = await openPicker(TWO)
    await userEvent.type(filter, 'PASS')
    expect(screen.getByRole('button', { name: /password reset/i })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /greeting/i })).toBeNull()

    await userEvent.clear(filter)
    await userEvent.type(filter, 'body of')
    expect(screen.getByText('No matches')).toBeTruthy()
  })

  it('says so when there is none for this ticket', async () => {
    await openPicker([])
    expect(screen.getByText('No canned responses available for this ticket.')).toBeTruthy()
  })

  it('closes on Escape', async () => {
    await openPicker(TWO)
    await userEvent.keyboard('{Escape}')
    expect(picker()).toBeNull()
  })

  it('closes on a click outside it, and stays open on one inside', async () => {
    const filter = await openPicker(TWO)
    fireEvent.mouseDown(filter)
    expect(picker()).not.toBeNull()
    fireEvent.mouseDown(document.body)
    expect(picker()).toBeNull()
  })
})
