import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { useAuthStore } from '@/store/auth'
import * as ticketsApi from '@/api/tickets'

vi.mock('@/components/editor/MarkdownEditor', () => ({
  MarkdownEditor: (p: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Description text" value={p.value} onChange={(e) => p.onChange(e.target.value)} />
  ),
}))

// The ticket is filed before its files go up, and a custom field value can be
// dropped by a 201. The form says what did not make it, and nothing before it
// is known.

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))
vi.mock('@/components/Layout', () => ({
  Layout: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

import { NewTicketPage } from './NewTicketPage'

beforeEach(() => {
  vi.restoreAllMocks()
  navigate.mockReset()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Sam', role: 'user', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue([{ id: 'cat-1', name: 'Network', active: true, sort_order: 1 }] as any)
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue([])
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([{
    id: 'a-1', field_def_id: 'f-1', scope_type: 'category', scope_id: 'cat-1', sort_order: 1,
    visible_on_new: true, required_on_new: false,
    field_def: { id: 'f-1', name: 'Asset tag', field_type: 'text', options: [], active: true, sort_order: 1 },
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }] as any)
})

async function submit(files: File[] = []) {
  const { container } = renderWithQuery(<NewTicketPage />)
  await screen.findByRole('option', { name: 'Network' })
  fireEvent.change(screen.getByLabelText(/category/i), { target: { value: 'cat-1' } })
  fireEvent.change(await screen.findByLabelText('Asset tag'), { target: { value: 'A-7' } })
  fireEvent.change(screen.getByLabelText(/subject/i), { target: { value: 'Printer down' } })
  fireEvent.change(screen.getByLabelText('Description text'), { target: { value: 'It stopped.' } })
  if (files.length > 0) fireEvent.change(container.querySelector('input[type="file"]')!, { target: { files } })
  fireEvent.click(screen.getByRole('button', { name: 'Submit ticket' }))
}
const created = (warnings?: unknown) =>
  vi.spyOn(ticketsApi, 'createTicket').mockResolvedValue({ id: 't-1', warnings } as never)
const toTicket = { to: '/tickets/$id', params: { id: 't-1' } }

describe('a ticket that was created with something missing', () => {
  it('names the custom field that was not saved, and offers the ticket', async () => {
    created([{ field: 'custom_fields', field_id: 'f-1', reason: 'inactive' }])
    await submit()

    expect((await screen.findByRole('alert')).textContent).toContain('These fields were not saved: Asset tag.')
    expect(navigate).not.toHaveBeenCalled()
    // It is filed: sending the form again would file a second one.
    expect(screen.queryByRole('button', { name: 'Submit ticket' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'View ticket' }))
    expect(navigate).toHaveBeenCalledWith(toTicket)
  })

  it('goes straight to the ticket for a notice that is not about a field', async () => {
    created([{ field: 'reporter_email', reason: 'no_link_sent' }])
    await submit()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(toTicket))
  })

  it('says files failed only after one has', async () => {
    created()
    let refuse: (reason: Error) => void = () => {}
    vi.spyOn(ticketsApi, 'uploadAttachment').mockReturnValue(new Promise((_resolve, reject) => { refuse = reject }))
    await submit([new File(['x'], 'a.txt')])

    await screen.findByText('Uploading…')
    expect(screen.queryByText('Some files failed to upload.')).toBeNull()
    refuse(new Error('no'))
    expect(await screen.findByText('Some files failed to upload.')).toBeTruthy()
  })

  it('never says so when every file went up', async () => {
    created()
    const seen: boolean[] = []
    vi.spyOn(ticketsApi, 'uploadAttachment').mockImplementation(async () => {
      seen.push(document.body.textContent!.includes('failed to upload'))
      return {} as never
    })
    await submit([new File(['x'], 'a.txt'), new File(['y'], 'a.txt')])
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(toTicket))
    expect([...seen, document.body.textContent!.includes('failed to upload')]).toEqual([false, false, false])
  })
})
