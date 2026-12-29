import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { CopiedOnCard } from './CopiedOnCard'

// WP-22: the Copied on card as staff see it. Each row shows the address, the
// linked account's state (staff only), the tier the row gives on this ticket,
// and its flags. Staff can add an address (with the "Can reply" box) and remove
// any row.

const TICKET_ID = 'tkt-1'

const ROWS = [
  {
    id: 'c1', email: 'boss@customer.example', added_by: 'staff', added_by_user_id: 'u-2',
    created_at: '2026-10-01T09:00:00Z', can_reply: true, staff_grant: true,
    user_id: 'u-7', account: { display_name: 'Boss Person', role: 'user', state: 'active' },
    access: 'reply',
  },
  {
    id: 'c2', email: 'guest@customer.example', added_by: 'staff', added_by_user_id: 'u-2',
    created_at: '2026-10-01T09:05:00Z', can_reply: false, staff_grant: true,
    access: 'read',
  },
  {
    id: 'c3', email: 'gone@customer.example', added_by: 'requester',
    created_at: '2026-10-01T09:10:00Z', can_reply: true, staff_grant: false,
    user_id: 'u-8', account: { display_name: 'Gone Person', role: 'user', state: 'deleted' },
    access: 'reply',
  },
  {
    id: 'c4', email: 'promoted@customer.example', added_by: 'staff', added_by_user_id: 'u-2',
    created_at: '2026-10-01T09:15:00Z', can_reply: true, staff_grant: true,
    user_id: 'u-9', account: { display_name: 'Promoted Person', role: 'staff', state: 'active' },
    access: 'reply_notes',
  },
]

afterEach(() => vi.restoreAllMocks())

function serve(rows = ROWS) {
  const get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}/ccs`) {
      return Promise.resolve({ data: { ccs: rows, total: rows.length } })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  return get
}

describe('CopiedOnCard, as staff', () => {
  it('shows every address with the account state and the tier each row gives', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    const boss = await screen.findByText('boss@customer.example')
    const row = boss.closest('li') as HTMLElement
    expect(within(row).getByText('Can reply')).toBeTruthy()
    expect(within(row).getByText('Boss Person')).toBeTruthy()

    const guest = screen.getByText('guest@customer.example').closest('li') as HTMLElement
    expect(within(guest).getByText('Read only')).toBeTruthy()

    const gone = screen.getByText('gone@customer.example').closest('li') as HTMLElement
    expect(within(gone).getByText('Deleted account')).toBeTruthy()

    const promoted = screen.getByText('promoted@customer.example').closest('li') as HTMLElement
    expect(within(promoted).getByText('Can reply, reads internal notes')).toBeTruthy()
  })

  it('removes any row with a delete on that row', async () => {
    serve()
    const del = vi.spyOn(api, 'delete').mockResolvedValue({ data: {} })
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    const guest = (await screen.findByText('guest@customer.example')).closest('li') as HTMLElement
    await userEvent.click(within(guest).getByRole('button', { name: /remove/i }))

    await waitFor(() => expect(del).toHaveBeenCalledWith(`/tickets/${TICKET_ID}/ccs/c2`))
  })
})
