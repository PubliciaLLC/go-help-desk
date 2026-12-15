import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { FieldDef, FieldPlacement, FieldUsage } from '@/api/types'

// Staff-only fields (#603, B1): the editor's "Who sees it" choice, what it asks
// before it shows requesters what staff wrote, and the guest switch it turns off.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/custom-fields' } }),
  useSearch: () => ({}),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children }: any) => <a href={to}>{children}</a>,
}))

import { CustomFieldsPage } from './CustomFieldsPage'

const D = '2026-01-01T00:00:00Z'
const HARDWARE = { id: 'c-1', name: 'Hardware', active: true }

function def(over: Partial<FieldDef> & Pick<FieldDef, 'id' | 'name'>): FieldDef {
  return { field_type: 'text', sort_order: 1, active: true, created_at: D, ...over }
}

function place(id: string, field: string, over: Partial<FieldPlacement> = {}): FieldPlacement {
  return {
    id, field_def_id: field, scope_type: 'category', scope_id: 'c-1', sort_order: 0, visible_on_new: true,
    required_on_new: false, category: HARDWARE, type: null, item: null, ...over,
  }
}

function fakeServer(defs: FieldDef[], placements: Record<string, FieldPlacement[]>, usage: Record<string, FieldUsage> = {}) {
  let rows = structuredClone(defs)
  vi.spyOn(api, 'get').mockImplementation((async (url: string) => {
    const m = url.match(/^\/admin\/custom-fields\/([^/]+)\/(assignments|usage)$/)
    if (url === '/admin/custom-fields') return { data: rows.map((d) => ({ ...d, place_count: (placements[d.id] ?? []).length })) }
    if (m && m[2] === 'assignments') return { data: placements[m[1]] ?? [] }
    if (m && m[2] === 'usage') return { data: usage[m[1]] ?? { tickets_with_value: 0, values: [] } }
    return { data: [] }
  }) as never)
  const patch = vi.spyOn(api, 'patch').mockImplementation((async (url: string, body: Partial<FieldDef>) => {
    const id = url.split('/').pop()!
    rows = rows.map((d) => (d.id === id ? { ...d, ...body } : d))
    return { data: rows.find((d) => d.id === id) }
  }) as never)
  const post = vi.spyOn(api, 'post').mockImplementation((async (_url: string, body: Record<string, unknown>) => {
    const created = def({ id: 'f-new', name: body.name as string, staff_only: body.staff_only as boolean | undefined })
    rows = [...rows, created]
    return { data: created }
  }) as never)
  return { patch, post }
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: D, updated_at: D,
    },
  })
})

async function expand(name: string) {
  await userEvent.click(await screen.findByRole('button', { name: new RegExp(`^${name}`) }))
  return screen.findByRole('group', { name })
}

const CAUSE = def({ id: 'f-cause', name: 'Root cause' })
const SECRET = def({ id: 'f-secret', name: 'Internal note', staff_only: true, sort_order: 2 })

describe('the field editor: Who sees it', () => {
  it('offers Requester and staff, and Staff only, with the field\'s choice selected', async () => {
    fakeServer([CAUSE, SECRET], {})
    renderWithQuery(<CustomFieldsPage />)

    let row = await expand('Root cause')
    const group = await within(row).findByRole('radiogroup', { name: 'Who sees it' })
    expect((within(group).getByRole('radio', { name: 'Requester and staff' }) as HTMLInputElement).checked).toBe(true)
    expect((within(group).getByRole('radio', { name: 'Staff only' }) as HTMLInputElement).checked).toBe(false)
    expect(within(row).getByText(/never see a staff-only field or its value/)).toBeTruthy()

    row = await expand('Internal note')
    const staffOnly = within(row).getByRole('radio', { name: 'Staff only' }) as HTMLInputElement
    expect(staffOnly.checked).toBe(true)
  })

  it('saves Staff only with the rest of the details, and narrows without asking', async () => {
    const { patch } = fakeServer([CAUSE], {}, { 'f-cause': { tickets_with_value: 12, values: [] } })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')

    await userEvent.click(await within(row).findByRole('radio', { name: 'Staff only' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/custom-fields/f-cause', { staff_only: true }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks, with the number of tickets, before showing requesters what staff wrote', async () => {
    const { patch } = fakeServer([SECRET], {}, { 'f-secret': { tickets_with_value: 12, values: [] } })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Internal note')

    await userEvent.click(await within(row).findByRole('radio', { name: 'Requester and staff' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/12 tickets hold a value for Internal note/)).toBeTruthy()
    expect(within(dialog).getByText(/requesters, and anyone copied, will see these values/)).toBeTruthy()
    expect(patch).not.toHaveBeenCalled()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Show them' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/custom-fields/f-secret', { staff_only: false }))
  })

  it('does not change anything when the question is answered no', async () => {
    const { patch } = fakeServer([SECRET], {}, { 'f-secret': { tickets_with_value: 1, values: [] } })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Internal note')
    await userEvent.click(await within(row).findByRole('radio', { name: 'Requester and staff' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/1 ticket holds a value/)).toBeTruthy()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(patch).not.toHaveBeenCalled()
  })

  it('does not ask when no ticket holds a value', async () => {
    const { patch } = fakeServer([SECRET], {}, { 'f-secret': { tickets_with_value: 0, values: [] } })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Internal note')
    await userEvent.click(await within(row).findByRole('radio', { name: 'Requester and staff' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/custom-fields/f-secret', { staff_only: false }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks anyway when the count of tickets could not be loaded', async () => {
    const { patch } = fakeServer([SECRET], {})
    const ok = vi.mocked(api.get).getMockImplementation()!
    vi.mocked(api.get).mockImplementation(((url: string) => (
      url.endsWith('/usage') ? Promise.reject(new Error('down')) : ok(url)
    )) as never)
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Internal note')
    await userEvent.click(await within(row).findByRole('radio', { name: 'Requester and staff' }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/Some tickets may hold a value for Internal note/)).toBeTruthy()
    expect(patch).not.toHaveBeenCalled()
  })

  it('is on the create form, and is sent only when chosen', async () => {
    const { post } = fakeServer([], {})
    renderWithQuery(<CustomFieldsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /New field/ }))
    await userEvent.type(screen.getByLabelText('Name'), 'Cause')
    await userEvent.click(screen.getByRole('radio', { name: 'Staff only' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create field' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][1]).toMatchObject({ name: 'Cause', staff_only: true })
  })

  it('does not send staff_only for a field left as Requester and staff', async () => {
    const { post } = fakeServer([], {})
    renderWithQuery(<CustomFieldsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /New field/ }))
    await userEvent.type(screen.getByLabelText('Name'), 'Plain')
    await userEvent.click(screen.getByRole('button', { name: 'Create field' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][1]).not.toHaveProperty('staff_only')
  })

  it('marks a staff-only field in the list', async () => {
    fakeServer([CAUSE, SECRET], {})
    renderWithQuery(<CustomFieldsPage />)
    const secret = await screen.findByRole('group', { name: 'Internal note' })
    // The row's own badge, not the radio of the editor, which is closed.
    expect(within(secret).getByText('Staff only')).toBeTruthy()
    const plain = await screen.findByRole('group', { name: 'Root cause' })
    expect(within(plain).queryByText('Staff only')).toBeNull()
  })
})

describe('the field editor: guests', () => {
  it('disables Staff only while a place offers the field to guests, and says which', async () => {
    fakeServer([CAUSE], { 'f-cause': [place('a-1', 'f-cause', { visible_to_guests: true })] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')

    const radio = (await within(row).findByRole('radio', { name: 'Staff only' })) as HTMLInputElement
    await waitFor(() => expect(radio.disabled).toBe(true))
    expect(within(row).getByText('Turn off Offer to guests at Hardware first.')).toBeTruthy()
  })

  it('disables Offer to guests on every place of a staff-only field, with a hint', async () => {
    fakeServer([SECRET], { 'f-secret': [place('a-1', 'f-secret')] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Internal note')

    const box = (await within(row).findByRole('checkbox', { name: 'Offer to guests at Hardware' })) as HTMLInputElement
    expect(box.disabled).toBe(true)
    expect(within(row).getByText(/Guests are never offered a staff-only field/)).toBeTruthy()
  })
})

// Locked once resolved (#603, B2): the field's own rule about who may change a
// value after the ticket is first resolved. Its own checkbox, not part of Who sees it.
describe('the field editor: Locked once resolved', () => {
  const SERIAL = def({ id: 'f-serial', name: 'Serial number', locked_once_resolved: true, sort_order: 3 })

  it('is a checkbox that says what it does, ticked for a locked field', async () => {
    fakeServer([CAUSE, SERIAL], {})
    renderWithQuery(<CustomFieldsPage />)

    let row = await expand('Root cause')
    const box = (await within(row).findByRole('checkbox', { name: /Locked once resolved/ })) as HTMLInputElement
    expect(box.checked).toBe(false)
    expect(within(row).getByText(/After the ticket is first resolved, only an administrator can change it/)).toBeTruthy()

    row = await expand('Serial number')
    expect((within(row).getByRole('checkbox', { name: /Locked once resolved/ }) as HTMLInputElement).checked).toBe(true)
  })

  it('saves it with the rest of the details, and asks nothing', async () => {
    const { patch } = fakeServer([CAUSE], {}, { 'f-cause': { tickets_with_value: 12, values: [] } })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')
    await userEvent.click(await within(row).findByRole('checkbox', { name: /Locked once resolved/ }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/custom-fields/f-cause', { locked_once_resolved: true }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('unlocks it the same way', async () => {
    const { patch } = fakeServer([SERIAL], {})
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Serial number')
    await userEvent.click(await within(row).findByRole('checkbox', { name: /Locked once resolved/ }))
    await userEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/custom-fields/f-serial', { locked_once_resolved: false }))
  })

  it('is on the create form, and is sent only when chosen', async () => {
    const { post } = fakeServer([], {})
    renderWithQuery(<CustomFieldsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /New field/ }))
    await userEvent.type(screen.getByLabelText('Name'), 'Serial')
    await userEvent.click(screen.getByRole('checkbox', { name: /Locked once resolved/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Create field' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][1]).toMatchObject({ name: 'Serial', locked_once_resolved: true })
  })

  it('does not send it for a field left unlocked', async () => {
    const { post } = fakeServer([], {})
    renderWithQuery(<CustomFieldsPage />)
    await userEvent.click(await screen.findByRole('button', { name: /New field/ }))
    await userEvent.type(screen.getByLabelText('Name'), 'Plain')
    await userEvent.click(screen.getByRole('button', { name: 'Create field' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(post.mock.calls[0][1]).not.toHaveProperty('locked_once_resolved')
  })

  it('marks a locked field in the list, and no other', async () => {
    fakeServer([CAUSE, SERIAL], {})
    renderWithQuery(<CustomFieldsPage />)
    const locked = await screen.findByRole('group', { name: 'Serial number' })
    expect(within(locked).getByText('Locked')).toBeTruthy()
    const plain = await screen.findByRole('group', { name: 'Root cause' })
    expect(within(plain).queryByText('Locked')).toBeNull()
  })
})
