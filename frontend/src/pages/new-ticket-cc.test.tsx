import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axios from 'axios'
import { renderWithQuery } from '@/test/render'
import { useAuthStore } from '@/store/auth'
import * as ticketsApi from '@/api/tickets'
import * as adminApi from '@/api/admin'

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Description text" value={p.value} onChange={(e) => p.onChange(e.target.value)} />
  ),
}))

// WP-23: the Copy recipients chips on the new-ticket form. Offered only while
// copy recipients are on; the addresses go with the ticket; a 422 that names
// cc[n] marks that chip.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
}))
vi.mock('@/components/Layout', () => ({
  Layout: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

import { NewTicketPage } from './NewTicketPage'

const CATEGORIES = [{ id: 'cat-1', name: 'Network', active: true, sort_order: 1 }]

function signInAs(role: 'user' | 'staff') {
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: `${role}@example.com`,
      display_name: 'Sam',
      role,
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

// The site, in the guest position Copy recipients only unless told otherwise:
// there a requester may copy (S6). Off is no guest submission and no guest copies.
function site(ccOn: boolean, position: 'copy_only' | 'off' = 'copy_only') {
  vi.spyOn(adminApi, 'getSiteConfig').mockResolvedValue({
    name: 'Help', logo_url: '', version: 'test',
    ticket_cc_enabled: ccOn, ticket_cc_max_per_ticket: 10,
    guest_submission_enabled: false,
    guest_cc_enabled: position === 'copy_only',
  })
}

// The chip that shows an address.
function chip(address: string): HTMLElement {
  return screen.getByText(address).closest('li') as HTMLElement
}

let createTicket: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  vi.restoreAllMocks()
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue(CATEGORIES as any)
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  createTicket = vi.spyOn(ticketsApi, 'createTicket').mockResolvedValue({ id: 't-1' } as any)
})

async function fillTicket(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText(/subject/i), 'Printer on 3')
  fireEvent.change(screen.getByLabelText('Description text'), { target: { value: 'It stopped.' } })
  await screen.findByRole('option', { name: 'Network' })
  await user.selectOptions(screen.getByLabelText(/category/i), 'cat-1')
}

describe('the copy recipients field on a new ticket', () => {
  it('is offered to a requester while copy recipients are on, and sends the addresses', async () => {
    signInAs('user')
    site(true)
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fillTicket(user)

    const input = await screen.findByLabelText(/copy recipients/i)
    await user.type(input, 'one@example.com{Enter}')
    await user.type(input, 'two@example.com{Enter}')
    await user.click(screen.getByRole('button', { name: /submit ticket/i }))

    await waitFor(() => expect(createTicket).toHaveBeenCalled())
    expect(createTicket.mock.calls[0][0]).toMatchObject({
      cc: ['one@example.com', 'two@example.com'],
    })
  })

  it('is not offered while copy recipients are off', async () => {
    signInAs('user')
    site(false)
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fillTicket(user)

    expect(screen.queryByLabelText(/copy recipients/i)).toBeNull()
  })

  it('is hidden from a requester in the guest position Off, and still offered to staff', async () => {
    signInAs('user')
    site(true, 'off')
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fillTicket(user)
    await screen.findByRole('button', { name: /submit ticket/i })
    expect(screen.queryByLabelText(/copy recipients/i)).toBeNull()
  })

  it('is offered to staff in the guest position Off', async () => {
    signInAs('staff')
    site(true, 'off')
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fillTicket(user)
    expect(await screen.findByLabelText(/copy recipients/i)).toBeTruthy()
  })

  it('a 422 naming cc[1] marks the second chip and keeps what was typed', async () => {
    signInAs('staff')
    site(true)
    // An axios failure, as the client produces it: extractError reads only those.
    createTicket.mockRejectedValueOnce(
      Object.assign(new axios.AxiosError('Request failed with status code 422'), {
        response: {
          status: 422,
          data: { error: { code: 'cc_address_unavailable', message: 'That address cannot be copied.', field: 'cc[1]' } },
        },
      }),
    )
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fillTicket(user)

    const input = await screen.findByLabelText(/copy recipients/i)
    await user.type(input, 'ok@example.com{Enter}')
    await user.type(input, 'bad@example.com{Enter}')
    await user.click(screen.getByRole('button', { name: /submit ticket/i }))

    await screen.findByText('That address cannot be copied.')
    expect(chip('bad@example.com').getAttribute('data-invalid')).toBe('true')
    expect(chip('ok@example.com').hasAttribute('data-invalid')).toBe(false)
    expect((screen.getByLabelText(/subject/i) as HTMLInputElement).value).toBe('Printer on 3')
  })
})
