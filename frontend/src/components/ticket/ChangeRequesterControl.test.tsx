import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import * as ticketsApi from '@/api/tickets'
import { useAuthStore } from '@/store/auth'
import { ChangeRequesterControl } from './ChangeRequesterControl'

// #857: staff and administrators change a ticket's requester from the ticket
// page. Nobody is emailed, so the dialog says how to tell the new requester,
// and a refusal from the server stays in the dialog.

const TICKET = 'tkt-1'
const ADA = { id: 'u-ada', display_name: 'Ada Lovelace', email: 'ada@example.com' }

function signIn() {
  useAuthStore.setState({
    user: {
      id: 'u-me', email: 'sam@example.com', display_name: 'Sam Staff', role: 'staff',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

function refusal(status: number, code: string, message: string) {
  return { isAxiosError: true, response: { status, data: { error: { code, message } } } }
}

function ticketAfter(name: string) {
  return { id: TICKET, tracking_number: 'TKT-0001', subject: 's', requester: { name, email: 'x@example.com' } }
}

let put: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  signIn()
  vi.spyOn(ticketsApi, 'lookupRequesters').mockResolvedValue([ADA])
  put = vi.spyOn(api, 'put').mockResolvedValue({ data: ticketAfter('Ada Lovelace') } as never)
})
afterEach(() => vi.restoreAllMocks())

function openDialog(user: ReturnType<typeof userEvent.setup>) {
  return user.click(screen.getByRole('button', { name: 'Change requester' }))
}

function dialog() {
  return screen.getByRole('dialog', { name: 'Change requester' })
}

// The dialog's own confirm button. The page's Change button is outside it.
function confirm() {
  return within(dialog()).getByRole('button', { name: 'Change requester' })
}

describe('ChangeRequesterControl', () => {
  it('opens a dialog with focus inside it, and Escape closes it', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    expect(dialog()).toBeTruthy()
    await waitFor(() => expect(dialog().contains(document.activeElement)).toBe(true))
    expect(dialog().textContent).toContain('Nobody is emailed.')
    expect(dialog().textContent).toContain('post a public reply with Notify customer on')

    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(put).not.toHaveBeenCalled()
  })

  it('sends the picked account as reporter_user_id', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(confirm())

    await waitFor(() => expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_user_id: 'u-ada' }))
  })

  it('sends an address with its name and no phone when the phone is blank', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Email address' }))
    await user.type(within(dialog()).getByLabelText('Requester email'), 'new.person@example.com')
    await user.type(within(dialog()).getByLabelText('Requester name (required)'), 'Ann Lee')
    await user.click(confirm())

    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, {
        reporter_email: 'new.person@example.com',
        guest_name: 'Ann Lee',
      }),
    )
  })

  it('sends the caller id for Me, explicitly', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Me' }))
    await user.click(confirm())

    await waitFor(() => expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_user_id: 'u-me' }))
  })

  it('shows a refusal inside the dialog, which stays open', async () => {
    put.mockRejectedValue(refusal(429, 'rate_limited', 'too many tickets filed with reporter_email; please wait and try again'))
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Email address' }))
    await user.type(within(dialog()).getByLabelText('Requester email'), 'new.person@example.com')
    await user.type(within(dialog()).getByLabelText('Requester name (required)'), 'Ann Lee')
    await user.click(confirm())

    const alert = await within(dialog()).findByRole('alert')
    expect(alert.textContent).toBe('too many tickets filed with reporter_email; please wait and try again')
    expect(screen.getByRole('dialog', { name: 'Change requester' })).toBeTruthy()
    expect(screen.getByRole('status').textContent).toBe('')
  })

  it('refuses to send with nobody picked, and says why, inside the dialog', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(confirm())

    expect((await within(dialog()).findByRole('alert')).textContent).toBe(
      'Pick a requester from the search results, or choose Me.',
    )
    expect(put).not.toHaveBeenCalled()
  })

  it('on success closes, announces the new requester, and puts focus back on Change', async () => {
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(confirm())

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(screen.getByRole('status').textContent).toBe('Requester changed to Ada Lovelace.')
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Change requester' })))
  })
})
