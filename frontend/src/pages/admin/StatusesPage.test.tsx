import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { StatusesPage } from './StatusesPage'

vi.mock('@/components/Layout', () => ({
  Layout: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
}))

const statuses = [
  { id: 's-new', name: 'New', kind: 'system', color: '#111111', sort_order: 1, active: true, ticket_count: 3 },
  { id: 's-wip', name: 'Working', kind: 'custom', color: '#222222', sort_order: 5, active: true, ticket_count: 1 },
  { id: 's-old', name: 'Old', kind: 'custom', color: '#333333', sort_order: 9, active: false, ticket_count: 1 },
]

const refusal = { isAxiosError: true, response: { data: { error: { message: 'no thanks' } } } }

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: statuses })
})

afterEach(() => vi.restoreAllMocks())

const row = async (name: string) => (await screen.findByText(name, { selector: 'td' })).closest('tr')!

async function openEdit(name: string) {
  const user = userEvent.setup()
  const view = renderWithQuery(<StatusesPage />)
  await user.click(within(await row(name)).getByRole('button', { name: 'Edit' }))
  return { user, ...view }
}

describe('editing a status', () => {
  it('sends name, colour and sort order for a custom status, and refreshes the lists', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    const { user, queryClient } = await openEdit('Working')
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    expect(screen.getByText('Edit status')).toBeTruthy()
    expect(screen.getByText(/reopen target/)).toBeTruthy()
    const name = screen.getByLabelText('Name')
    await user.clear(name)
    await user.type(name, 'In progress')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(patch).toHaveBeenCalledWith('/admin/statuses/s-wip', { name: 'In progress', color: '#222222', sort_order: 5 })
    await waitFor(() => expect(screen.queryByText('Edit status')).toBeNull())
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['statuses'] })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['security-warnings'] })
  })

  it('has no name box for a system status and sends no name', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    const { user } = await openEdit('New')
    expect(screen.queryByLabelText('Name')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(patch).toHaveBeenCalledWith('/admin/statuses/s-new', { color: '#111111', sort_order: 1 })
  })

  it('shows a refusal in the form', async () => {
    vi.spyOn(api, 'patch').mockRejectedValue(refusal)
    const { user } = await openEdit('Working')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect((await screen.findByRole('alert')).textContent).toContain('no thanks')
  })

  it('opens an empty form for a new status after an edit', async () => {
    const { user } = await openEdit('Working')
    await user.click(screen.getByRole('button', { name: 'New Status' }))
    expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('')
    expect((screen.getByLabelText('Sort order') as HTMLInputElement).value).toBe('10')
  })
})

describe('failures on the statuses page', () => {
  it.each([['Working', 'Deactivate'], ['Old', 'Reactivate']])('says when %s cannot be toggled', async (name, button) => {
    vi.spyOn(api, 'patch').mockRejectedValue(refusal)
    const user = userEvent.setup()
    renderWithQuery(<StatusesPage />)
    await user.click(within(await row(name)).getByRole('button', { name: button }))
    expect((await screen.findByRole('alert')).textContent).toContain('no thanks')
  })

  it('says the list could not be loaded, not that there are no statuses', async () => {
    vi.mocked(api.get).mockRejectedValue(new Error('down'))
    renderWithQuery(<StatusesPage />)
    expect((await screen.findByRole('alert')).textContent).toContain('Could not load statuses')
    expect(screen.queryByText('No statuses configured.')).toBeNull()
  })
})
