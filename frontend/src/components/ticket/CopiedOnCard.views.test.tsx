import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { CopiedOnCard } from './CopiedOnCard'

// G7 r1 (S4, S5): the requester view of the card, and what the card shows to
// each view. A requester never sees account state, a Remove only where the
// server says removable, no "Can reply" box, and an add body of exactly
// {emails}. Every Remove is named for its address, a result is announced, and
// the add error is tied to its input.

const TICKET_ID = 'tkt-1'

// The data carries account state on purpose: the card must hide it from a
// requester even when the server (wrongly) sent it.
const ROWS = [
  {
    id: 'c1', email: 'boss@customer.example', added_by: 'staff', removable: false,
    account: { display_name: 'Boss Person', role: 'user', state: 'deleted' },
    access: 'reply',
  },
  {
    id: 'c2', email: 'mine@customer.example', added_by: 'requester', removable: true,
    access: 'read',
  },
]

afterEach(() => vi.restoreAllMocks())

function serve(rows: unknown[] = ROWS) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}/ccs`) {
      return Promise.resolve({ data: { ccs: rows, total: rows.length } })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('CopiedOnCard, as a requester', () => {
  it('shows no account state, even when the data carries it', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="requester" />)

    const boss = (await screen.findByText('boss@customer.example')).closest('li') as HTMLElement
    expect(within(boss).queryByText('Deleted account')).toBeNull()
    expect(screen.queryByText('Boss Person')).toBeNull()
    expect(screen.queryByText(/Can reply/)).toBeNull()
  })

  it('offers Remove only on the rows the server marks removable', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="requester" />)

    const boss = (await screen.findByText('boss@customer.example')).closest('li') as HTMLElement
    expect(within(boss).queryByRole('button', { name: /remove/i })).toBeNull()

    const mine = screen.getByText('mine@customer.example').closest('li') as HTMLElement
    expect(within(mine).getByRole('button', { name: 'Remove mine@customer.example' })).toBeTruthy()
  })

  it('has no Can reply box, and sends an add as exactly {emails}', async () => {
    serve()
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { ccs: ROWS, total: 2 } })
    const user = userEvent.setup()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="requester" />)

    expect(screen.queryByRole('checkbox', { name: 'Can reply' })).toBeNull()
    await user.type(screen.getByRole('textbox'), 'new@example.com')
    await user.click(screen.getByRole('button', { name: 'Add' }))

    await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
    expect(post).toHaveBeenCalledWith(`/tickets/${TICKET_ID}/ccs`, { emails: ['new@example.com'] })
  })
})

describe('CopiedOnCard, staff with copies switched off', () => {
  it('lists the copies for clearing, and offers no add form', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" canAdd={false} />)

    expect(await screen.findByText('boss@customer.example')).toBeTruthy()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Remove boss@customer.example' })).toBeTruthy()
  })
})

describe('CopiedOnCard, accessibility', () => {
  it('names each Remove for its address', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    expect(await screen.findByRole('button', { name: 'Remove boss@customer.example' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Remove mine@customer.example' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Remove' })).toBeNull()
  })

  it('announces a successful add and a successful remove', async () => {
    serve()
    vi.spyOn(api, 'post').mockResolvedValue({ data: { ccs: ROWS, total: 2 } })
    vi.spyOn(api, 'delete').mockResolvedValue({ data: {} })
    const user = userEvent.setup()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    await user.type(await screen.findByRole('textbox'), 'new@example.com')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('Added new@example.com'))

    await user.click(screen.getByRole('button', { name: 'Remove mine@customer.example' }))
    await waitFor(() => expect(screen.getByRole('status').textContent).toContain('Removed mine@customer.example'))
  })

  it('ties an add error to its input', async () => {
    serve()
    vi.spyOn(api, 'post').mockRejectedValue(
      Object.assign(new Error('refused'), { isAxiosError: true, response: { status: 422, data: { error: 'refused' } } }),
    )
    const user = userEvent.setup()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    const input = await screen.findByRole('textbox')
    await user.type(input, 'bad@example.com')
    await user.click(screen.getByRole('button', { name: 'Add' }))

    const alert = await screen.findByRole('alert')
    expect(alert.id).not.toBe('')
    expect(input.getAttribute('aria-describedby')).toContain(alert.id)
  })

  it('shows errors in the danger foreground colour, which holds contrast in dark mode', async () => {
    serve([])
    vi.spyOn(api, 'get').mockRejectedValue(new Error('down'))
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    const alert = await screen.findByRole('alert')
    expect(alert.className).toContain('text-danger-fg')
    expect(alert.className).not.toMatch(/(^|\s)text-danger(\s|$)/)
  })

  it.each(['staff', 'requester', 'copy'] as const)('has no axe violations as %s', async (view) => {
    serve(view === 'copy' ? [{ id: 'c2', email: 'mine@customer.example', self: true, access: 'reply' }] : ROWS)
    const { container } = renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view={view} />)

    await screen.findByText(view === 'copy' ? 'You were copied on this ticket' : 'mine@customer.example')
    const result = await axe.run(container)
    expect(result.violations).toEqual([])
  })
})
