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

// B2: the new-ticket form sends an Idempotency-Key. The key belongs to the
// request: a resubmit of the same form is a retry and reuses it; a form whose
// text changed is a new request and gets a new one; a success renews it.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
}))
vi.mock('@/components/Layout', () => ({
  Layout: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

import { NewTicketPage } from './NewTicketPage'

const CATEGORIES = [{ id: 'cat-1', name: 'Network', active: true, sort_order: 1 }]

let createTicket: ReturnType<typeof vi.spyOn>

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
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'u@example.com', display_name: 'Sam', role: 'user', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(adminApi, 'getSiteConfig').mockResolvedValue({
    name: 'Help', logo_url: '', version: 'test', ticket_cc_enabled: false, ticket_cc_max_per_ticket: 10,
    guest_submission_enabled: false, guest_cc_enabled: false,
  })
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue(CATEGORIES as any)
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  createTicket = vi.spyOn(ticketsApi, 'createTicket').mockResolvedValue({ id: 't-1' } as any)
})

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText(/subject/i), 'Printer on 3')
  fireEvent.change(screen.getByLabelText('Description text'), { target: { value: 'It stopped.' } })
  await screen.findByRole('option', { name: 'Network' })
  await user.selectOptions(screen.getByLabelText(/category/i), 'cat-1')
}

const submit = () => screen.getByRole('button', { name: /submit ticket/i })
const keyOf = (n: number) => createTicket.mock.calls[n][1] as string | undefined

describe('the new-ticket form and its Idempotency-Key', () => {
  it('sends a key the server accepts', async () => {
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fill(user)
    await user.click(submit())

    await waitFor(() => expect(createTicket).toHaveBeenCalledTimes(1))
    expect(keyOf(0)).toMatch(/^[\x21-\x7E]{1,128}$/)
  })

  it('a resubmit after a failure reuses the key', async () => {
    createTicket.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fill(user)
    await user.click(submit())
    await screen.findByRole('alert')
    await user.click(submit())

    await waitFor(() => expect(createTicket).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBe(keyOf(0))
  })

  it('editing the text after a failure makes it a new request with a new key', async () => {
    createTicket.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fill(user)
    await user.click(submit())
    await screen.findByRole('alert')
    await user.type(screen.getByLabelText(/subject/i), ' again')
    await user.click(submit())

    await waitFor(() => expect(createTicket).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBeTruthy()
    expect(keyOf(1)).not.toBe(keyOf(0))
  })

  it('a success renews the key', async () => {
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fill(user)
    await user.click(submit())
    await waitFor(() => expect(createTicket).toHaveBeenCalledTimes(1))
    await waitFor(() => expect((submit() as HTMLButtonElement).disabled).toBe(false))
    await user.click(submit())

    await waitFor(() => expect(createTicket).toHaveBeenCalledTimes(2))
    expect(keyOf(0)).toBeTruthy()
    expect(keyOf(1)).toBeTruthy()
    expect(keyOf(1)).not.toBe(keyOf(0))
  })

  it('outcome_unknown says it will not be sent twice', async () => {
    createTicket.mockRejectedValueOnce(unknownOutcome())
    const user = userEvent.setup()
    renderWithQuery(<NewTicketPage />)
    await fill(user)
    await user.click(submit())

    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toBe('We could not confirm this was saved. Try again: it will not be sent twice.')
  })
})
