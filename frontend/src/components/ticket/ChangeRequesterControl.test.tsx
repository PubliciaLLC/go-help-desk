import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useQuery } from '@tanstack/react-query'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import * as adminApi from '@/api/admin'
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

// A staff member's ticket, as the single-ticket GET answers it: the requester
// object, the ids and updated_at (which a real change moves).
function staffTicket(over: Record<string, unknown> = {}) {
  return {
    id: TICKET, tracking_number: 'TKT-0001', subject: 's',
    reporter_user_id: 'u-ada', updated_at: '2026-12-17T10:00:00Z',
    requester: { name: 'Ada Lovelace', email: 'ada@example.com' },
    ...over,
  }
}

// The page's ticket query on screen, as it is on the real page.
function WithTicket({ id = TICKET, onMovedAway }: { id?: string; onMovedAway?: () => void }) {
  useQuery({ queryKey: ['ticket', id], queryFn: () => ticketsApi.getTicket(id) })
  return <ChangeRequesterControl ticketId={id} onMovedAway={onMovedAway} />
}

// The PUT answers the bare ticket, as the server does: no requester object (that
// is only on the single-ticket GET). The ids are the ones the change wrote.
function bareTicket(reporter_user_id: string | null, guest_email?: string) {
  return {
    id: TICKET, tracking_number: 'TKT-0001', subject: 's',
    ...(reporter_user_id ? { reporter_user_id } : {}),
    ...(guest_email ? { guest_email } : {}),
  }
}

let put: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  signIn()
  vi.spyOn(adminApi, 'getSiteConfig').mockResolvedValue({ name: 'Desk', logo_url: '', version: '1', email_enabled: false } as never)
  vi.spyOn(ticketsApi, 'lookupRequesters').mockResolvedValue([ADA])
  put = vi.spyOn(api, 'put').mockResolvedValue({ data: bareTicket('u-ada') } as never)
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

  it('announces Me as the caller, by name, when the change is to Me', async () => {
    put.mockResolvedValue({ data: bareTicket('u-me') } as never)
    const user = userEvent.setup()
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Me' }))
    await user.click(confirm())

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Requester changed to Sam Staff.'))
  })

  it('announces "unchanged" when the server wrote nothing: same updated_at, same ids', async () => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: staffTicket() } as never)
    put.mockResolvedValue({ data: staffTicket() } as never)
    const user = userEvent.setup()
    renderWithQuery(<WithTicket />)
    await waitFor(() => expect(api.get).toHaveBeenCalled())

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(confirm())

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Requester unchanged.'))
    expect(put).toHaveBeenCalledTimes(1)
  })

  it('announces a change that only moved the guest name (same address, same ids)', async () => {
    // The server's state: the GET answers what the PUT wrote.
    let current: Record<string, unknown> = staffTicket({
      reporter_user_id: undefined, guest_email: 'ann@example.com', guest_name: 'Ann Lee',
      requester: { name: 'Ann Lee', email: 'ann@example.com' },
    })
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET}`) return Promise.resolve({ data: current })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    put.mockImplementation(((_url: string, body: { guest_name: string }) => {
      current = {
        ...current, guest_name: body.guest_name, requester: { name: body.guest_name, email: 'ann@example.com' },
        updated_at: '2026-12-17T11:00:00Z',
      }
      // The PUT answers the bare ticket: the ids, no requester object.
      return Promise.resolve({ data: { id: TICKET, tracking_number: 'TKT-0001', subject: 's', guest_email: 'ann@example.com', updated_at: '2026-12-17T11:00:00Z' } })
    }) as never)
    const user = userEvent.setup()
    renderWithQuery(<WithTicket />)
    await waitFor(() => expect(api.get).toHaveBeenCalled())

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Email address' }))
    await user.type(within(dialog()).getByLabelText('Requester email'), 'ann@example.com')
    await user.type(within(dialog()).getByLabelText('Requester name (required)'), 'Ann Smith')
    await user.click(confirm())

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Requester changed to Ann Smith.'))
  })

  it('does not trust a stale cache: a change the cache did not show is still announced', async () => {
    // The cache holds the ticket as it was before someone else's change.
    vi.spyOn(api, 'get').mockResolvedValue({ data: staffTicket() } as never)
    put.mockResolvedValue({ data: staffTicket({ updated_at: '2026-12-17T12:00:00Z' }) } as never)
    const user = userEvent.setup()
    renderWithQuery(<WithTicket />)
    await waitFor(() => expect(api.get).toHaveBeenCalled())

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(confirm())

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Requester changed to Ada Lovelace.'))
  })

  it('ignores the result when the page has moved to another ticket before the refetch lands', async () => {
    const onMovedAway = vi.fn()
    let gets = 0
    let rejectA!: (e: unknown) => void
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET}`) {
        gets++
        if (gets === 1) return Promise.resolve({ data: staffTicket() })
        // The refetch after the change hangs until the test answers it.
        return new Promise((_, reject) => { rejectA = reject })
      }
      if (url === '/tickets/tkt-2') return Promise.resolve({ data: staffTicket({ id: 'tkt-2' }) })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    put.mockResolvedValue({ data: staffTicket({ updated_at: '2026-12-17T12:00:00Z' }) } as never)
    const user = userEvent.setup()
    const { rerender } = renderWithQuery(<WithTicket onMovedAway={onMovedAway} />)
    await waitFor(() => expect(gets).toBe(1))

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Me' }))
    await user.click(confirm())
    await waitFor(() => expect(gets).toBe(2))

    // Browser Back: the same control, now for another ticket.
    rerender(<WithTicket id="tkt-2" onMovedAway={onMovedAway} />)
    rejectA(refusal(404, 'not_found', 'not found'))
    await new Promise((r) => setTimeout(r, 50))

    expect(onMovedAway).not.toHaveBeenCalled()
    expect(screen.getByRole('status').textContent).toBe('')
  })

  it('refreshes the ticket, the audit feed, the list and the copies after a change', async () => {
    const { queryClient } = renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    const user = userEvent.setup()

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Me' }))
    await user.click(confirm())

    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(4))
    expect(invalidate.mock.calls.map((c) => (c[0] as { queryKey: unknown[] }).queryKey)).toEqual([
      ['ticket', TICKET],
      ['ticketAudit', TICKET],
      ['tickets'],
      ['ccs', TICKET],
    ])
  })

  it('tells the page when the ticket can no longer be read after a change (scoped staff)', async () => {
    const onMovedAway = vi.fn()
    // A ticket on the page, so the refetch after the change actually happens.
    function WithTicket() {
      useQuery({ queryKey: ['ticket', TICKET], queryFn: () => ticketsApi.getTicket(TICKET) })
      return <ChangeRequesterControl ticketId={TICKET} onMovedAway={onMovedAway} />
    }
    let gone = false
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET}`) {
        return gone
          ? Promise.reject(refusal(404, 'not_found', 'not found'))
          : Promise.resolve({ data: bareTicket('u-me') })
      }
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    put.mockImplementation((() => {
      gone = true
      return Promise.resolve({ data: bareTicket('u-ada') })
    }) as never)
    const user = userEvent.setup()
    renderWithQuery(<WithTicket />)
    await waitFor(() => expect(api.get).toHaveBeenCalled())

    await openDialog(user)
    await user.click(within(dialog()).getByRole('radio', { name: 'Me' }))
    await user.click(confirm())

    await waitFor(() => expect(onMovedAway).toHaveBeenCalledTimes(1))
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

// #1124: the box appears only when the instance can mail, and for a typed
// address only while guest submission is on. Unticked, the change is sent as
// it always was.
describe('ChangeRequesterControl: notify the new requester', () => {
  function site(over: Record<string, unknown>) {
    vi.spyOn(adminApi, 'getSiteConfig').mockResolvedValue({ name: 'Desk', logo_url: '', version: '1', ...over } as never)
  }

  function box() {
    return within(dialog()).queryByRole('checkbox', { name: 'Notify the new requester' })
  }

  it('hides the box, and says nobody is emailed, when email is off', async () => {
    const user = userEvent.setup()
    site({ email_enabled: false, guest_submission_enabled: true })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(dialog().textContent).toContain('Nobody is emailed.'))
    expect(box()).toBeNull()
  })

  it('offers the box unticked when email is on, and sends the flag only when ticked', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: true })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    expect((box() as HTMLInputElement).checked).toBe(false)
    expect(dialog().textContent).toContain('The new requester is emailed only if you tick the box.')

    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(box() as HTMLElement)
    await user.click(confirm())
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_user_id: 'u-ada', notify_new_requester: true }),
    )
  })

  it('sends today\'s body when the box is left unticked', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: true })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(confirm())
    await waitFor(() => expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_user_id: 'u-ada' }))
  })

  it('hides the box for a typed address while guest submission is off', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: false })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    await user.click(within(dialog()).getByRole('radio', { name: 'Email address' }))
    expect(box()).toBeNull()
    expect(dialog().textContent).toContain('Nobody is emailed.')
  })

  it('is unticked again when the dialog is reopened', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: true })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    await user.click(box() as HTMLElement)
    expect((box() as HTMLInputElement).checked).toBe(true)
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    expect((box() as HTMLInputElement).checked).toBe(false)
  })

  it('is unticked when the dialog is opened again after a change went through', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: true })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(box() as HTMLElement)
    await user.click(confirm())
    await waitFor(() => expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_user_id: 'u-ada', notify_new_requester: true }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    expect((box() as HTMLInputElement).checked).toBe(false)
  })

  it('does not send the flag once the box is hidden by a typed address with guest submission off', async () => {
    const user = userEvent.setup()
    site({ email_enabled: true, guest_submission_enabled: false })
    renderWithQuery(<ChangeRequesterControl ticketId={TICKET} />)

    await openDialog(user)
    await waitFor(() => expect(box()).not.toBeNull())
    await user.click(within(dialog()).getByRole('radio', { name: 'Another user' }))
    await user.type(within(dialog()).getByLabelText('Search users'), 'ada')
    await user.click(await within(dialog()).findByRole('button', { name: /ada lovelace/i }))
    await user.click(box() as HTMLElement)
    await user.click(within(dialog()).getByRole('radio', { name: 'Email address' }))
    expect(box()).toBeNull()
    await user.type(within(dialog()).getByLabelText('Requester email'), 'new.person@example.com')
    await user.type(within(dialog()).getByLabelText('Requester name (required)'), 'Ann Lee')
    await user.click(confirm())

    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(`/tickets/${TICKET}/requester`, { reporter_email: 'new.person@example.com', guest_name: 'Ann Lee' }),
    )
  })
})
