import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Resolution notes were stored and mailed, and no page showed them or, on a
// plain resolve, took them.

const TICKET_ID = 'tkt-1'

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: TICKET_ID }),
  useRouterState: () => ({ location: { pathname: `/tickets/${TICKET_ID}` } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { TicketDetailPage } from './TicketDetailPage'

const STATUSES = [
  { id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#888', active: true, ticket_count: 1 },
  { id: 'st-resolved', name: 'Resolved', kind: 'system', sort_order: 2, color: '#4caf50', active: true, ticket_count: 0 },
]

function serve(role: 'staff' | 'user', statusId: string, notes?: string) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Sam', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}`) {
      return Promise.resolve({
        data: {
          id: TICKET_ID, tracking_number: 'TKT-0001', subject: 'Printer is on fire', description: 'x',
          category_id: 'cat-1', priority: 'high', status_id: statusId, created_at: '2026-09-20T10:00:00Z', sla: null,
          resolution_notes: notes,
        },
      })
    }
    if (url === '/statuses') return Promise.resolve({ data: STATUSES })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

beforeEach(() => vi.restoreAllMocks())

describe('reading resolution notes', () => {
  it.each(['staff', 'user'] as const)('shows them to %s on a resolved ticket', async (role) => {
    serve(role, 'st-resolved', 'Replaced the fuser.')
    renderWithQuery(<TicketDetailPage />)
    expect(await screen.findByText('Replaced the fuser.')).toBeTruthy()
    expect(await screen.findByText('Resolution notes')).toBeTruthy()
  })

  it('says they are from the last resolution once the ticket is open again', async () => {
    serve('staff', 'st-new', 'Replaced the fuser.')
    renderWithQuery(<TicketDetailPage />)
    await screen.findByText('Replaced the fuser.')
    expect(await screen.findByText('Notes from the last resolution')).toBeTruthy()
  })

  it.each([undefined, ''])('shows no card when they are %j', async (notes) => {
    serve('staff', 'st-resolved', notes)
    renderWithQuery(<TicketDetailPage />)
    await screen.findByText('Printer is on fire')
    expect(screen.queryByText('Resolution notes')).toBeNull()
  })

  it('waits for the statuses, so the card never shows under the wrong title', async () => {
    serve('staff', 'st-resolved', 'Replaced the fuser.')
    const answer = vi.mocked(api.get).getMockImplementation()!
    vi.mocked(api.get).mockImplementation(((url: string) =>
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      url === '/statuses' ? new Promise(() => {}) : answer(url)) as any)
    renderWithQuery(<TicketDetailPage />)
    await screen.findByText('Printer is on fire')
    expect(screen.queryByText('Replaced the fuser.')).toBeNull()
  })
})

describe('writing resolution notes', () => {
  it('keeps the typed text when the server refuses', async () => {
    serve('staff', 'st-new')
    vi.spyOn(api, 'post').mockRejectedValue(
      new AxiosError('failed', '400', undefined, undefined, {
        status: 400, data: { error: { code: 'bad_request', message: 'a required field is empty' } },
        statusText: '', headers: {},
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        config: {} as any,
      }),
    )
    renderWithQuery(<TicketDetailPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Resolve with notes' }))
    await userEvent.type(screen.getByLabelText('Resolution notes'), 'Replaced the fuser.')
    await userEvent.click(screen.getByRole('button', { name: 'Resolve ticket' }))

    expect(await screen.findByText('a required field is empty')).toBeTruthy()
    expect((screen.getByLabelText('Resolution notes') as HTMLTextAreaElement).value).toBe('Replaced the fuser.')
  })

  it('sends what was typed, and only once there is something', async () => {
    serve('staff', 'st-new')
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    renderWithQuery(<TicketDetailPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Resolve with notes' }))

    const send = screen.getByRole('button', { name: 'Resolve ticket' }) as HTMLButtonElement
    expect(send.disabled).toBe(true)
    await userEvent.type(screen.getByLabelText('Resolution notes'), ' Replaced the fuser. ')
    await userEvent.click(send)

    await waitFor(() => expect(post).toHaveBeenCalledWith(`/tickets/${TICKET_ID}/resolve`, { notes: 'Replaced the fuser.' }))
    await waitFor(() => expect(screen.queryByLabelText('Resolution notes')).toBeNull())
  })

  it('leaves Mark Resolved a single click with no notes', async () => {
    serve('staff', 'st-new')
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: {} })
    renderWithQuery(<TicketDetailPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Mark Resolved' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith(`/tickets/${TICKET_ID}/resolve`, { notes: undefined }))
  })

  it('does not let Mark Resolved throw away typed notes', async () => {
    serve('staff', 'st-new')
    renderWithQuery(<TicketDetailPage />)
    const mark = (await screen.findByRole('button', { name: 'Mark Resolved' })) as HTMLButtonElement
    await userEvent.click(screen.getByRole('button', { name: 'Resolve with notes' }))
    expect(mark.disabled).toBe(false) // nothing typed, nothing to lose
    await userEvent.type(screen.getByLabelText('Resolution notes'), 'Replaced the fuser.')
    expect(mark.disabled).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(mark.disabled).toBe(false)
  })

  it('keeps typed notes when its toggle is clicked again', async () => {
    serve('staff', 'st-new')
    renderWithQuery(<TicketDetailPage />)
    const toggle = await screen.findByRole('button', { name: 'Resolve with notes' })
    await userEvent.click(toggle)
    await userEvent.click(toggle) // empty: shuts
    expect(screen.queryByLabelText('Resolution notes')).toBeNull()
    await userEvent.click(toggle)
    await userEvent.type(screen.getByLabelText('Resolution notes'), 'Replaced the fuser.')
    await userEvent.click(toggle)
    expect((screen.getByLabelText('Resolution notes') as HTMLTextAreaElement).value).toBe('Replaced the fuser.')
  })
})
