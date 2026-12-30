import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { useQuery } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { CustomFieldsPanel } from './CustomFieldsPanel'
import * as ticketsApi from '@/api/tickets'
import type { Assignment, FieldDef, TicketFieldValue } from '@/api/types'

// Bug 2 (#603): the card used to show only the fields that already held a value,
// so a field that was empty at creation, or was never on the new-ticket form,
// could not be filled in afterwards. Staff now see every field the ticket has.

function def(id: string, name: string, over: Partial<FieldDef> = {}): FieldDef {
  return { id, name, field_type: 'text', sort_order: 1, active: true, created_at: '', ...over }
}

function assignment(d: FieldDef, scope: Assignment['scope_type']): Assignment {
  return {
    id: `a-${d.id}`,
    field_def_id: d.id,
    field_def: d,
    scope_type: scope,
    scope_id: 's',
    sort_order: 1,
    visible_on_new: true,
    required_on_new: false,
  }
}

function held(d: FieldDef, value: string): TicketFieldValue {
  return {
    ticket_id: 't1',
    field_def_id: d.id,
    field_name: d.name,
    field_type: d.field_type,
    options: d.options,
    value,
    updated_at: '',
  }
}

// A value as a requester is sent it (1.3.0, H3): the four keys and no more.
function heldNarrow(d: FieldDef, value: string): TicketFieldValue {
  return { field_def_id: d.id, field_name: d.name, field_type: d.field_type, value }
}

function setup(opts: {
  fields: Assignment[]
  values: TicketFieldValue[]
  staff: boolean
}) {
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue(opts.fields)
  vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue(opts.values)
  return renderWithQuery(
    <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={opts.staff} />
  )
}

// The labels in the card, top to bottom. "Inactive" markers are not labels.
function labels() {
  return screen.getAllByText(/^(Region|Order|Tier|Owner|Legacy|Stray)$/).map((e) => e.textContent)
}

beforeEach(() => {
  vi.restoreAllMocks()
})

describe('CustomFieldsPanel, staff', () => {
  it('shows an empty active field and saves a value typed into it', async () => {
    const region = def('f1', 'Region')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({ fields: [assignment(region, 'category')], values: [], staff: true })

    expect(await screen.findByText('Region')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Region'), 'EMEA')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f1: 'EMEA' }))
  })

  it('refreshes the audit log after a save', async () => {
    vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    const { queryClient } = setup({ fields: [assignment(def('f1', 'Region'), 'category')], values: [], staff: true })
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Region'), 'EMEA')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['ticketAudit', 't1'] }))
  })

  it('shows an inactive field that holds a value as read-only, marked Inactive', async () => {
    const legacy = def('f1', 'Legacy', { active: false })
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({ fields: [assignment(legacy, 'category')], values: [held(legacy, 'old data')], staff: true })

    expect(await screen.findByText('old data')).toBeTruthy()
    expect(screen.getByText('Inactive')).toBeTruthy()

    // No active field, so nothing to edit, and the inactive one is never sent.
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(put).not.toHaveBeenCalled()
  })

  it('keeps an inactive field read-only while the active ones are being edited, and does not send it', async () => {
    const region = def('f1', 'Region')
    const legacy = def('f2', 'Legacy', { active: false })
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({
      fields: [assignment(region, 'category'), assignment(legacy, 'category')],
      values: [held(legacy, 'old data')],
      staff: true,
    })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Region')).toBeTruthy()
    expect(screen.queryByLabelText('Legacy')).toBeNull()
    expect(screen.getByText('old data')).toBeTruthy()

    await userEvent.type(screen.getByLabelText('Region'), 'EMEA')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f1: 'EMEA' }))
  })

  it('does not show an inactive field that holds no value', async () => {
    const region = def('f1', 'Region')
    const legacy = def('f2', 'Legacy', { active: false })
    setup({ fields: [assignment(region, 'category'), assignment(legacy, 'category')], values: [], staff: true })

    expect(await screen.findByText('Region')).toBeTruthy()
    expect(screen.queryByText('Legacy')).toBeNull()
    expect(screen.queryByText('Inactive')).toBeNull()
  })

  it('keeps the order the server resolved, grouped by level, and puts a detached field last', async () => {
    const tier = def('f1', 'Tier')
    const order = def('f2', 'Order')
    const region = def('f3', 'Region')
    const stray = def('f4', 'Stray')
    setup({
      // The resolver already groups by level: category, then type, then item.
      fields: [assignment(tier, 'category'), assignment(order, 'type'), assignment(region, 'item')],
      // The value list comes back in a different order, and holds a field the
      // ticket's classification no longer attaches.
      values: [held(stray, 'x'), held(region, 'r'), held(tier, 't')],
      staff: true,
    })

    await screen.findByText('Tier')
    expect(labels()).toEqual(['Tier', 'Order', 'Region', 'Stray'])
  })

  it('shows a detached field that holds a value as read-only', async () => {
    const region = def('f1', 'Region')
    const stray = def('f2', 'Stray')
    setup({ fields: [assignment(region, 'category')], values: [held(stray, 'left behind')], staff: true })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(screen.getByText('left behind')).toBeTruthy()
    expect(screen.queryByLabelText('Stray')).toBeNull()
  })

  it('shows nothing when the ticket has no fields at all', async () => {
    const { container } = setup({ fields: [], values: [], staff: true })
    await waitFor(() => expect(ticketsApi.listTicketCustomFields).toHaveBeenCalled())
    expect(container.innerHTML).toBe('')
  })
})

// Bug 3 (#603): Save used to send every editable field, so one stale value the
// server now refuses (a retired option, say) blocked a change to any other field.
describe('CustomFieldsPanel, Save sends only what changed', () => {
  it('sends only the field that was edited', async () => {
    const region = def('f1', 'Region')
    const owner = def('f2', 'Owner')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({
      fields: [assignment(region, 'category'), assignment(owner, 'category')],
      values: [held(region, 'EMEA'), held(owner, 'Ada')],
      staff: true,
    })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Owner'), ' L')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f2: 'Ada L' }))
  })

  it('sends an emptied field as an empty string, which clears it', async () => {
    const region = def('f1', 'Region')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({ fields: [assignment(region, 'category')], values: [held(region, 'EMEA')], staff: true })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.clear(screen.getByLabelText('Region'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f1: '' }))
  })

  it('does not send a field that was changed and then put back', async () => {
    const region = def('f1', 'Region')
    const owner = def('f2', 'Owner')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({
      fields: [assignment(region, 'category'), assignment(owner, 'category')],
      values: [held(region, 'EMEA')],
      staff: true,
    })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Region'), 'X')
    await userEvent.type(screen.getByLabelText('Region'), '{Backspace}')
    await userEvent.type(screen.getByLabelText('Owner'), 'Ada')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f2: 'Ada' }))
  })

  it('sends nothing, and leaves edit mode, when nothing changed', async () => {
    const region = def('f1', 'Region')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({ fields: [assignment(region, 'category')], values: [held(region, 'EMEA')], staff: true })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(screen.queryByRole('button', { name: 'Save' })).toBeNull())
    expect(put).not.toHaveBeenCalled()
  })

  it('lets a ticket holding a retired option save another field', async () => {
    // The stored value is no longer among the field's options. It is not sent,
    // so the server has nothing to refuse it for.
    const colour = def('f1', 'Region', { field_type: 'select', options: ['red', 'blue'] })
    const owner = def('f2', 'Owner')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({
      fields: [assignment(colour, 'category'), assignment(owner, 'category')],
      values: [held(colour, 'green')],
      staff: true,
    })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Owner'), 'Ada')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f2: 'Ada' }))
  })
})

describe('CustomFieldsPanel, requester', () => {
  // A requester edits nothing after filing a ticket (owner, 1.3.0), and is sent
  // exactly the values that hold something, already in the order the page shows
  // them. So the card is that list, and the fields call, which answers them only
  // the rows their new-ticket form shows, is never made.
  it('shows the values the server sent, in its order, with no Edit and no call for the fields', async () => {
    const tier = def('f1', 'Tier')
    const region = def('f3', 'Region')
    const legacy = def('f4', 'Legacy', { active: false })
    const resolve = vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([
      heldNarrow(tier, 't'), heldNarrow(region, 'r'), heldNarrow(legacy, 'old'),
    ])
    renderWithQuery(<CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={false} />)

    await screen.findByText('Tier')
    expect(labels()).toEqual(['Tier', 'Region', 'Legacy'])
    expect(screen.getByText('old')).toBeTruthy()
    expect(screen.queryByText('Inactive')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(resolve).not.toHaveBeenCalled()
  })

  it('shows nothing when no field holds a value', async () => {
    const resolve = vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([])
    const { container } = renderWithQuery(
      <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={false} />
    )
    await waitFor(() => expect(ticketsApi.listTicketCustomFields).toHaveBeenCalled())
    expect(container.innerHTML).toBe('')
    expect(resolve).not.toHaveBeenCalled()
  })

  it('is read-only even for a select, and reads `value`, never `options`', async () => {
    const tier = def('f1', 'Tier', { field_type: 'select', options: ['Gold', 'Silver'] })
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([heldNarrow(tier, 'Bronze')])
    renderWithQuery(<CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={false} />)

    expect(await screen.findByText('Bronze')).toBeTruthy()
    expect(screen.queryByRole('combobox')).toBeNull()
    expect(screen.queryByRole('option')).toBeNull()
    expect(screen.queryByText(/retired/)).toBeNull()
  })

  it('does not read options a server did send, either', async () => {
    const tier = def('f1', 'Tier', { field_type: 'select', options: ['Gold', 'Silver'] })
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([held(tier, 'Bronze')])
    renderWithQuery(<CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={false} />)

    expect(await screen.findByText('Bronze')).toBeTruthy()
    expect(screen.queryByRole('option')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })
})

describe('CustomFieldsPanel, a retired option', () => {
  // The ticket routes list only the options in use. A ticket that still holds a
  // retired one has to show it as the current choice, and not let it be picked.
  it('shows a held retired value as the current choice, labelled (retired) and disabled', async () => {
    const tier = def('f1', 'Tier', { field_type: 'select', options: ['Gold', 'Silver'] })
    setup({ fields: [assignment(tier, 'category')], values: [held(tier, 'Bronze')], staff: true })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const select = screen.getByLabelText('Tier') as HTMLSelectElement
    expect(select.value).toBe('Bronze')
    const retired = screen.getByRole('option', { name: 'Bronze (retired)' }) as HTMLOptionElement
    expect(retired.disabled).toBe(true)
    expect(retired.selected).toBe(true)
  })

  it('keeps the retired choice listed after staff pick another, and still saves only the change', async () => {
    const tier = def('f1', 'Tier', { field_type: 'select', options: ['Gold', 'Silver'] })
    const region = def('f2', 'Region')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setup({ fields: [assignment(tier, 'category'), assignment(region, 'category')], values: [held(tier, 'Bronze')], staff: true })

    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    await userEvent.type(screen.getByLabelText('Region'), 'EMEA')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    // A ticket holding a retired option can still save another field.
    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f2: 'EMEA' }))
  })

  it('offers no retired entry for a value that is in use, or for an empty field', async () => {
    const tier = def('f1', 'Tier', { field_type: 'select', options: ['Gold', 'Silver'] })
    setup({ fields: [assignment(tier, 'category')], values: [held(tier, 'Gold')], staff: true })
    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(screen.queryByRole('option', { name: /retired/ })).toBeNull()
  })
})

describe('CustomFieldsPanel, when a load fails', () => {
  it('staff: a failed value load offers no Edit and never writes', async () => {
    const region = def('f1', 'Region')
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([assignment(region, 'category')])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockRejectedValue(new Error('boom'))
    renderWithQuery(
      <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin />
    )

    // Without the values every field would look empty, and Save would clear them all.
    expect((await screen.findByRole('alert')).textContent).toBe("Couldn't load custom fields.")
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.queryByText('Region')).toBeNull()
    expect(put).not.toHaveBeenCalled()
  })

  it('staff: a failed field load keeps the stored values read-only and says why', async () => {
    const region = def('f1', 'Region')
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([held(region, 'EMEA')])
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockRejectedValue(new Error('boom'))
    renderWithQuery(
      <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin />
    )

    expect(await screen.findByText('EMEA')).toBeTruthy()
    expect((await screen.findByRole('alert')).textContent).toMatch(/Couldn't load this ticket's fields/)
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })

  it('requester: a failed load shows no error, as before', async () => {
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockRejectedValue(new Error('boom'))
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
    const { container } = renderWithQuery(
      <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={false} />
    )
    await waitFor(() => expect(ticketsApi.listTicketCustomFields).toHaveBeenCalled())
    expect(container.innerHTML).toBe('')
  })
})

describe('CustomFieldsPanel, query cache', () => {
  // The Categories page caches one level's assignments under
  // ['ctiFields', category, type, item]. The panel needs the whole resolved
  // list, so it must not share that key.
  it('is not served the Categories page\'s item-level list', async () => {
    const tier = def('f1', 'Tier')
    const region = def('f2', 'Region')
    const itemOnly = [assignment(region, 'item')]
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([assignment(tier, 'category'), ...itemOnly])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([held(tier, 't'), held(region, 'r')])

    function CategoriesPageQuery() {
      useQuery({ queryKey: ['ctiFields', 'c1', 'ty1', 'i1'], queryFn: async () => itemOnly })
      return null
    }
    renderWithQuery(
      <>
        <CategoriesPageQuery />
        <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin />
      </>
    )

    await screen.findByText('Tier')
    expect(labels()).toEqual(['Tier', 'Region'])
  })
})

// Staff-only fields (#603, B1): staff are told which fields a requester will
// never read, so nobody types a note thinking the requester will see it, or the
// reverse. The server sends a requester no such field, so they see no marker.
describe('CustomFieldsPanel, staff-only fields', () => {
  it('marks a staff-only field for staff, on a field the ticket has and one it only holds', async () => {
    const cause = def('f1', 'Region', { staff_only: true })
    const orphan = def('f2', 'Owner', { staff_only: true })
    setup({
      fields: [assignment(cause, 'category'), assignment(def('f3', 'Tier'), 'category')],
      values: [held(cause, 'bad cable'), { ...held(orphan, 'kept'), staff_only: true }],
      staff: true,
    })

    expect(await screen.findByText('Region')).toBeTruthy()
    expect(screen.getAllByText('Staff only')).toHaveLength(2)
    const region = screen.getByText('Region').closest('div') as HTMLElement
    expect(region.textContent).toContain('Staff only')
    const tier = screen.getByText('Tier').closest('div') as HTMLElement
    expect(tier.textContent).not.toContain('Staff only')
  })

  it('shows a requester no marker', async () => {
    const plain = def('f1', 'Region')
    setup({ fields: [], values: [heldNarrow(plain, 'EMEA')], staff: false })
    expect(await screen.findByText('Region')).toBeTruthy()
    expect(screen.queryByText('Staff only')).toBeNull()
  })
})

// Locked once resolved (#603, B2): staff edit such a field until its ticket is
// first resolved, administrators only from then on. The page works out which it
// is (the ticket's own resolved_at, closed_at and reopen_count) and says so with
// `lockedClosed`; the server decides in any case and its words are shown on a
// refusal. A requester is never told a field is locked.
function setupLocked(opts: { staff: boolean; lockedClosed: boolean; values?: TicketFieldValue[] }) {
  const serial = def('f1', 'Region', { locked_once_resolved: true })
  const tier = def('f2', 'Tier')
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([assignment(serial, 'category'), assignment(tier, 'category')])
  vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue(opts.values ?? [held(serial, 'SN-1')])
  return renderWithQuery(
    <CustomFieldsPanel ticketId="t1" categoryId="c1" typeId="ty1" itemId="i1" isStaffOrAdmin={opts.staff} lockedClosed={opts.lockedClosed} />
  )
}

describe('CustomFieldsPanel, fields locked once resolved', () => {
  it('lets staff edit a locked field until the ticket is first resolved, and marks it', async () => {
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setupLocked({ staff: true, lockedClosed: false })

    expect(await screen.findByText('Locked once resolved')).toBeTruthy()
    expect(screen.queryByText(/Only an administrator can change/)).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    const input = screen.getByLabelText('Region')
    await userEvent.clear(input)
    await userEvent.type(input, 'SN-2')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f1: 'SN-2' }))
  })

  it('makes a locked field read-only for staff once the ticket has been resolved, and says who can change it', async () => {
    const put = vi.spyOn(ticketsApi, 'putTicketCustomFields').mockResolvedValue()
    setupLocked({ staff: true, lockedClosed: true })

    expect(await screen.findByText('Locked once resolved')).toBeTruthy()
    expect(screen.getByText('Only an administrator can change it now.')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.queryByLabelText('Region')).toBeNull()
    await userEvent.type(screen.getByLabelText('Tier'), 'Gold')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(put).toHaveBeenCalledWith('t1', { f2: 'Gold' }))
  })

  it('offers no Edit at all when every field the ticket has is locked and closed to the viewer', async () => {
    const serial = def('f1', 'Region', { locked_once_resolved: true })
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([assignment(serial, 'category')])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([held(serial, 'SN-1')])
    renderWithQuery(<CustomFieldsPanel ticketId="t1" categoryId="c1" isStaffOrAdmin lockedClosed />)
    expect(await screen.findByText('Region')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })

  it('keeps a locked field editable for an administrator on a resolved ticket', async () => {
    // The page passes lockedClosed false for an administrator.
    setupLocked({ staff: true, lockedClosed: false })
    await screen.findByText('Region')
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Region')).toBeTruthy()
  })

  it('marks a locked field held on a ticket that no longer attaches it', async () => {
    const orphan = def('f9', 'Owner', { locked_once_resolved: true })
    vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue([])
    vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue([{ ...held(orphan, 'kept'), locked_once_resolved: true }])
    renderWithQuery(<CustomFieldsPanel ticketId="t1" categoryId="c1" isStaffOrAdmin />)
    expect(await screen.findByText('Locked once resolved')).toBeTruthy()
  })

  it('shows a requester no marker, and the value as ever', async () => {
    const serial = def('f1', 'Region')
    setup({ fields: [], values: [heldNarrow(serial, 'SN-1')], staff: false })
    expect(await screen.findByText('SN-1')).toBeTruthy()
    expect(screen.queryByText('Locked once resolved')).toBeNull()
    expect(screen.queryByText(/administrator/)).toBeNull()
  })
})

// Required to resolve (#603, B3): a field the ticket's place requires before it is
// resolved, and that holds nothing, is marked for staff while the ticket is open,
// so they know what the server will ask for. The server decides in any case. A
// requester is never sent the setting, so never sees the marker.
function setupGate(opts: { staff: boolean; open?: boolean; values?: TicketFieldValue[]; requiredToResolve?: boolean }) {
  const cause = def('f1', 'Region')
  const tier = def('f2', 'Tier')
  const rows = [
    { ...assignment(cause, 'category'), required_to_resolve: opts.requiredToResolve ?? true },
    assignment(tier, 'category'),
  ]
  vi.spyOn(ticketsApi, 'resolveFieldsForCTI').mockResolvedValue(rows)
  vi.spyOn(ticketsApi, 'listTicketCustomFields').mockResolvedValue(opts.values ?? [])
  return renderWithQuery(
    <CustomFieldsPanel ticketId="t1" categoryId="c1" isStaffOrAdmin={opts.staff} resolveOpen={opts.open ?? true} />
  )
}

describe('CustomFieldsPanel, fields required to resolve', () => {
  it('marks an empty one for staff while the ticket is open, and no other', async () => {
    setupGate({ staff: true })
    expect(await screen.findAllByText('Needed to resolve')).toHaveLength(1)
    const label = screen.getByText('Region')
    expect(label.parentElement?.textContent).toContain('Needed to resolve')
    expect(screen.getByText('Tier').parentElement?.textContent).not.toContain('Needed to resolve')
  })

  it('stops marking it once it holds a value', async () => {
    setupGate({ staff: true, values: [held(def('f1', 'Region'), 'EMEA')] })
    await screen.findByText('Region')
    expect(screen.queryByText('Needed to resolve')).toBeNull()
  })

  it('does not mark a field whose place does not require it', async () => {
    setupGate({ staff: true, requiredToResolve: false })
    await screen.findByText('Region')
    expect(screen.queryByText('Needed to resolve')).toBeNull()
  })

  it('does not mark anything once the ticket is resolved: nothing is left to resolve', async () => {
    setupGate({ staff: true, open: false })
    await screen.findByText('Region')
    expect(screen.queryByText('Needed to resolve')).toBeNull()
  })

  it('marks nothing for a requester, who is never sent the setting', async () => {
    setupGate({ staff: false, values: [heldNarrow(def('f2', 'Tier'), 'Gold')] })
    await screen.findByText('Tier')
    expect(screen.queryByText('Needed to resolve')).toBeNull()
  })
})
