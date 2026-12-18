import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { FieldDef, FieldPlacement } from '@/api/types'

// Required to resolve (#603, B3): the place's own setting. A ticket filed under
// the place cannot be resolved while the field holds no value. It sits beside
// Required on each place of the field's editor, and is a PATCH of the place.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/custom-fields' } }),
  useSearch: () => ({}),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children }: any) => <a href={to}>{children}</a>,
}))

import { CustomFieldsPage } from './CustomFieldsPage'

const D = '2026-01-01T00:00:00Z'
const HARDWARE = { id: 'c-1', name: 'Hardware', active: true }
const LAPTOP = { id: 't-1', name: 'Laptop', active: true }

function def(over: Partial<FieldDef> & Pick<FieldDef, 'id' | 'name'>): FieldDef {
  return { field_type: 'text', sort_order: 1, active: true, created_at: D, ...over }
}

function place(id: string, field: string, over: Partial<FieldPlacement> = {}): FieldPlacement {
  return {
    id, field_def_id: field, scope_type: 'category', scope_id: 'c-1', sort_order: 0, visible_on_new: true,
    required_on_new: false, required_to_resolve: false, category: HARDWARE, type: null, item: null, ...over,
  }
}

function fakeServer(defs: FieldDef[], placements: Record<string, FieldPlacement[]>) {
  vi.spyOn(api, 'get').mockImplementation((async (url: string) => {
    const m = url.match(/^\/admin\/custom-fields\/([^/]+)\/(assignments|usage)$/)
    if (url === '/admin/custom-fields') return { data: defs.map((d) => ({ ...d, place_count: (placements[d.id] ?? []).length })) }
    if (m && m[2] === 'assignments') return { data: placements[m[1]] ?? [] }
    if (m && m[2] === 'usage') return { data: { tickets_with_value: 0, values: [] } }
    return { data: [] }
  }) as never)
  return vi.spyOn(api, 'patch').mockResolvedValue({ data: {} } as never)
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

describe('the field editor: Required to resolve, per place', () => {
  it('is a checkbox on each place, named for the place, ticked where the place requires it', async () => {
    fakeServer([CAUSE], {
      'f-cause': [
        place('a-1', 'f-cause', { required_to_resolve: true }),
        place('a-2', 'f-cause', { scope_type: 'type', scope_id: 't-1', type: LAPTOP }),
      ],
    })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')

    const hardware = (await within(row).findByRole('checkbox', { name: 'Required to resolve at Hardware' })) as HTMLInputElement
    const laptop = within(row).getByRole('checkbox', { name: 'Required to resolve at Hardware › Laptop' }) as HTMLInputElement
    expect(hardware.checked).toBe(true)
    expect(laptop.checked).toBe(false)
  })

  it('patches the place when it is toggled, and nothing else', async () => {
    const patch = fakeServer([CAUSE], { 'f-cause': [place('a-1', 'f-cause')] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')

    await userEvent.click(await within(row).findByRole('checkbox', { name: 'Required to resolve at Hardware' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/categories/c-1/fields/a-1', { required_to_resolve: true }))
  })

  it('stays available on a place that is not shown on the form: it has nothing to do with the form', async () => {
    fakeServer([CAUSE], { 'f-cause': [place('a-1', 'f-cause', { visible_on_new: false })] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')
    const box = (await within(row).findByRole('checkbox', { name: 'Required to resolve at Hardware' })) as HTMLInputElement
    expect(box.disabled).toBe(false)
  })

  it('says in words what the places add up to', async () => {
    fakeServer([CAUSE], { 'f-cause': [place('a-1', 'f-cause', { required_to_resolve: true })] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')
    expect(await within(row).findByText('Must hold a value before a ticket filed under Hardware (any type) is resolved.')).toBeTruthy()
  })

  it('warns when the field is also locked once resolved: staff cannot fill it on a reopened ticket', async () => {
    const LOCKED = def({ id: 'f-locked', name: 'Fix', locked_once_resolved: true })
    fakeServer([LOCKED], { 'f-locked': [place('a-1', 'f-locked', { required_to_resolve: true })] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Fix')
    expect(await within(row).findByText(/Locked once resolved as well/)).toBeTruthy()
    expect(within(row).getByText(/only an administrator can fill it in/)).toBeTruthy()
  })

  it('does not warn for a locked field no place requires, nor for a required field that is not locked', async () => {
    const LOCKED = def({ id: 'f-locked', name: 'Fix', locked_once_resolved: true })
    fakeServer([LOCKED, CAUSE], {
      'f-locked': [place('a-1', 'f-locked')],
      'f-cause': [place('a-2', 'f-cause', { required_to_resolve: true })],
    })
    renderWithQuery(<CustomFieldsPage />)
    const fix = await expand('Fix')
    await within(fix).findByRole('checkbox', { name: 'Required to resolve at Hardware' })
    expect(within(fix).queryByText(/Locked once resolved as well/)).toBeNull()
    const cause = await expand('Root cause')
    await within(cause).findByText(/Must hold a value before/)
    expect(within(cause).queryByText(/Locked once resolved as well/)).toBeNull()
  })

  it('says nothing of resolving for a field no place requires', async () => {
    fakeServer([CAUSE], { 'f-cause': [place('a-1', 'f-cause')] })
    renderWithQuery(<CustomFieldsPage />)
    const row = await expand('Root cause')
    await within(row).findByRole('checkbox', { name: 'Required to resolve at Hardware' })
    expect(within(row).queryByText(/Must hold a value before/)).toBeNull()
  })
})
