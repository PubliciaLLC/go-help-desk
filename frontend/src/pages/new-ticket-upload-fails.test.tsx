import { beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { useAuthStore } from '@/store/auth'
import * as ticketsApi from '@/api/tickets'
import * as adminApi from '@/api/admin'

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Description text" value={p.value} onChange={(e) => p.onChange(e.target.value)} />
  ),
}))

// The ticket is filed first and its files are sent after it. When one of them
// fails the ticket exists: the page says which file failed and why, offers the
// ticket, and does not move on as if all were well.

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))
vi.mock('@/components/Layout', () => ({ Layout: ({ children }: { children: React.ReactNode }) => <>{children}</> }))

import { NewTicketPage } from './NewTicketPage'

beforeEach(() => {
  vi.restoreAllMocks()
  navigate.mockReset()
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
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue([{ id: 'cat-1', name: 'Network', active: true, sort_order: 1 }] as any)
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
})

async function submitWithFiles() {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const create = vi.spyOn(ticketsApi, 'createTicket').mockResolvedValue({ id: 't-1' } as any)
  const { container } = renderWithQuery(<NewTicketPage />)
  await userEvent.type(screen.getByLabelText(/subject/i), 'Printer on 3')
  fireEvent.change(screen.getByLabelText('Description text'), { target: { value: 'It stopped.' } })
  await screen.findByRole('option', { name: 'Network' })
  await userEvent.selectOptions(screen.getByLabelText(/category/i), 'cat-1')
  await userEvent.upload(container.querySelector<HTMLInputElement>('input[type=file]')!, [
    new File(['b'], 'bad.png', { type: 'image/png' }),
    new File(['a'], 'good.png', { type: 'image/png' }),
  ])
  await userEvent.click(screen.getByRole('button', { name: /submit ticket/i }))
  return create
}

it('stays on the page, names the reason, still sends the other file, and offers the ticket', async () => {
  const upload = vi.spyOn(ticketsApi, 'uploadAttachment').mockImplementation((_id, f) =>
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    f.name === 'bad.png' ? Promise.reject(new Error('the scanner is not available')) : Promise.resolve({} as any))
  const create = await submitWithFiles()

  expect(await screen.findByText(/the scanner is not available/)).toBeTruthy()
  expect(upload.mock.calls.map(([id, f]) => [id, f.name])).toEqual([['t-1', 'bad.png'], ['t-1', 'good.png']])
  expect(create).toHaveBeenCalledTimes(1)
  expect(navigate).not.toHaveBeenCalled()

  // The ticket is filed: the page says so, and offers no second Submit.
  const view = await screen.findByRole('button', { name: 'View ticket' })
  expect(view.parentElement!.textContent).toContain('The ticket was created.')
  expect(view.parentElement!.textContent).toContain('Some files failed to upload.')
  expect(screen.queryByRole('button', { name: /submit ticket|uploading files/i })).toBeNull()

  await userEvent.click(view)
  expect(navigate).toHaveBeenCalledWith({ to: '/tickets/$id', params: { id: 't-1' } })
})

it('goes to the ticket when every file was sent', async () => {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'uploadAttachment').mockResolvedValue({} as any)
  await submitWithFiles()
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/tickets/$id', params: { id: 't-1' } }))
})
