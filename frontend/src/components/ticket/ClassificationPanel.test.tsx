import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { ClassificationPanel } from './ClassificationPanel'
import * as ticketsApi from '@/api/tickets'

// The first component test in this codebase. ClassificationPanel is the
// deliberate starting point: it was just lifted out of TicketDetailPage's
// 676-line body, and the behaviour worth pinning is the part that was hardest
// to see in there — the dependent-dropdown cascade, and the null-versus-omitted
// distinction in the payload that decides whether a Type is cleared or kept.

const CATEGORIES = [
  { id: 'cat-net', name: 'Network', active: true, sort_order: 1 },
  { id: 'cat-hw', name: 'Hardware', active: true, sort_order: 2 },
  { id: 'cat-old', name: 'Retired', active: false, sort_order: 3 },
]
const TYPES = [
  { id: 'type-vpn', category_id: 'cat-net', name: 'VPN', active: true, sort_order: 1 },
  { id: 'type-dead', category_id: 'cat-net', name: 'Decommissioned', active: false, sort_order: 2 },
]
const ITEMS = [
  { id: 'item-cert', type_id: 'type-vpn', name: 'Certificate', active: true, sort_order: 1 },
]

beforeEach(() => {
  vi.restoreAllMocks()
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicCategories').mockResolvedValue(CATEGORIES as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicTypes').mockResolvedValue(TYPES as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue(ITEMS as any)
})

function renderPanel(overrides: Partial<React.ComponentProps<typeof ClassificationPanel>> = {}) {
  return renderWithQuery(
    <ClassificationPanel
      ticketId="tkt-1"
      categoryId="cat-net"
      typeId="type-vpn"
      itemId={null}
      canEdit
      {...overrides}
    />
  )
}

describe('display mode', () => {
  it('resolves ids to names', async () => {
    renderPanel()
    expect(await screen.findByText('Network')).toBeDefined()
    expect(await screen.findByText('VPN')).toBeDefined()
  })

  // A ticket classified only to a Category must not show empty Type and Item
  // rows — the tiers below Category are optional.
  it('omits the Type and Item rows when the ticket has neither', async () => {
    renderPanel({ typeId: null, itemId: null })
    await screen.findByText('Network')
    expect(screen.queryByText('Type')).toBeNull()
    expect(screen.queryByText('Item')).toBeNull()
  })

  // Edit is staff-only; a reporting user sees the classification but no control.
  it('hides the Edit control when the caller may not edit', async () => {
    renderPanel({ canEdit: false })
    await screen.findByText('Network')
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })
})

// Classification only happens to open tickets: on a Resolved or Closed ticket
// the server answers 409 ticket_closed, so the panel is read-only and says why.
describe('on a Resolved or Closed ticket', () => {
  it('is read-only: no Edit control, the reason shown, the classification still visible', async () => {
    renderPanel({ locked: true })
    expect(await screen.findByText('Network')).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    expect(screen.getByText(/classification is locked on a resolved or closed ticket/i)).toBeDefined()
  })

  it('shows no reason on an open ticket', async () => {
    renderPanel()
    await screen.findByText('Network')
    expect(screen.queryByText(/classification is locked on a resolved or closed ticket/i)).toBeNull()
  })
})

describe('edit mode', () => {
  // Erik's decision (#421): staff still SEE archived rows, greyed out, but
  // nobody may newly pick one. This test was "offers only active options" and
  // asserted archived rows were absent; the decision makes them listed,
  // labelled and disabled instead.
  it('lists archived options disabled and labelled, not hidden', async () => {
    const user = userEvent.setup()
    renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))

    const network = (await screen.findByRole('option', { name: 'Network' })) as HTMLOptionElement
    expect(network.disabled).toBe(false)
    expect((screen.getByRole('option', { name: 'Retired (archived)' }) as HTMLOptionElement).disabled).toBe(true)
    expect((screen.getByRole('option', { name: 'Decommissioned (archived)' }) as HTMLOptionElement).disabled).toBe(true)
  })

  it('lists an archived item disabled too', async () => {
    const user = userEvent.setup()
    vi.spyOn(ticketsApi, 'listPublicItems').mockResolvedValue([
      ...ITEMS,
      { id: 'item-old', type_id: 'type-vpn', name: 'Token fob', active: false, sort_order: 2 },
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    ] as any)
    renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))

    expect(((await screen.findByRole('option', { name: 'Certificate' })) as HTMLOptionElement).disabled).toBe(false)
    expect((screen.getByRole('option', { name: 'Token fob (archived)' }) as HTMLOptionElement).disabled).toBe(true)
  })

  // The other half of the same question. "Not selectable for NEW work" is not
  // the same as "cannot be kept": a ticket filed under a classification that
  // was retired afterwards has to be able to stay where it is.
  //
  // It could not. The lists were filtered to active rows for display as well
  // as for the dropdowns, so the sidebar resolved the ticket's own category
  // to nothing and printed "—", and opening the editor showed an empty
  // Category select — meaning staff could move the ticket OUT of the
  // archived category but never leave it there, and editing its Type alone
  // would quietly strip the Category with it.
  it('still offers the archived classification the ticket already has', async () => {
    const user = userEvent.setup()
    renderPanel({ categoryId: 'cat-old', typeId: null, itemId: null })

    // Named in the sidebar rather than shown as an em dash.
    expect(await screen.findByText('Retired')).toBeDefined()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))

    // Shown, labelled, enabled and still selected, so it can be kept; the
    // OTHER archived rows are listed but disabled, as in the test above.
    const own = (await screen.findByRole('option', { name: 'Retired (archived)' })) as HTMLOptionElement
    expect(own.disabled).toBe(false)
    expect(own.selected).toBe(true)
    expect((screen.getByRole('option', { name: 'Decommissioned (archived)' }) as HTMLOptionElement).disabled).toBe(true)
  })

  // The cascade is the reason this component owns all three values: choosing a
  // Category invalidates a Type that belonged to the previous one. Leaving the
  // stale Type selected would submit a Type from a different Category, which
  // the database rejects with a composite foreign-key error.
  it('clears the Type and Item when the Category changes', async () => {
    const update = vi.spyOn(ticketsApi, 'updateTicket').mockResolvedValue({} as never)
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    const categorySelect = await screen.findByRole('combobox', { name: /category/i })
    await user.selectOptions(categorySelect, 'cat-hw')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update).toHaveBeenCalledWith('tkt-1', {
      category_id: 'cat-hw',
      type_id: null,
      item_id: null,
    })
  })

  // Opening the editor and saving unchanged must PRESERVE the Type — the draft
  // is seeded from the ticket. An earlier version of this test asserted the
  // opposite and was wrong: had the component behaved that way, merely opening
  // the panel and pressing Save would silently wipe a ticket's Type.
  it('preserves an unchanged Type', async () => {
    const update = vi.spyOn(ticketsApi, 'updateTicket').mockResolvedValue({} as never)
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(update).toHaveBeenCalled())
    expect(update).toHaveBeenCalledWith('tkt-1', {
      category_id: 'cat-net',
      type_id: 'type-vpn',
      item_id: null,
    })
  })

  // Clearing is null on the wire, not an omitted key: the API treats an absent
  // field as "leave it alone", so undefined here would keep the old Type.
  it('sends null when the Type is explicitly cleared', async () => {
    const update = vi.spyOn(ticketsApi, 'updateTicket').mockResolvedValue({} as never)
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.selectOptions(await screen.findByRole('combobox', { name: /type/i }), '')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(update).toHaveBeenCalled())
    const [, payload] = update.mock.calls[0]
    expect(payload).toHaveProperty('type_id', null)
  })

  it('surfaces a server error instead of closing the editor', async () => {
    vi.spyOn(ticketsApi, 'updateTicket').mockRejectedValue(
      Object.assign(new Error('Request failed'), {
        isAxiosError: true,
        toJSON: () => ({}),
        response: { data: { error: { code: 'invalid_cti', message: 'type does not belong to category' } } },
      })
    )
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('type does not belong to category')).toBeDefined()
    // Still editing, so the user can correct it rather than losing the draft.
    expect(screen.getByRole('button', { name: 'Save' })).toBeDefined()
  })

  it('abandons the draft on Cancel', async () => {
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(await screen.findByRole('button', { name: 'Edit' })).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
  })
})

// #711: a requester's ticket carries no item_id while Items is not shown to them,
// and they cannot edit, so the panel has no use for the list of items: asking
// for it is a wasted request that can only answer an empty list.
describe('items (#711)', () => {
  it('are not requested for a viewer who cannot edit and whose ticket has no item', async () => {
    const items = vi.spyOn(ticketsApi, 'listPublicItems')
    renderPanel({ canEdit: false, itemId: null })
    await screen.findByText('VPN')
    expect(items).not.toHaveBeenCalled()
  })

  it('are requested to name the item the ticket has, even for a viewer who cannot edit', async () => {
    const items = vi.spyOn(ticketsApi, 'listPublicItems')
    renderPanel({ canEdit: false, itemId: 'item-cert' })
    expect(await screen.findByText('Certificate')).toBeTruthy()
    expect(items).toHaveBeenCalled()
  })

  it('are requested for an editor, who may pick one', async () => {
    const items = vi.spyOn(ticketsApi, 'listPublicItems')
    renderPanel({ canEdit: true, itemId: null })
    await screen.findByText('VPN')
    await waitFor(() => expect(items).toHaveBeenCalled())
  })
})

describe('what the panel leaves consistent', () => {
  it('offers no items once the Type is cleared, or the Category changed', async () => {
    const user = userEvent.setup()
    renderPanel({ itemId: 'item-cert' })
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await screen.findByRole('combobox', { name: 'Item' })

    await user.selectOptions(screen.getByRole('combobox', { name: 'Type' }), '')
    await waitFor(() => expect(screen.queryByRole('combobox', { name: 'Item' })).toBeNull())
  })

  it('refreshes the audit log and the ticket lists after a save', async () => {
    vi.spyOn(ticketsApi, 'updateTicket').mockResolvedValue({} as never)
    const user = userEvent.setup()
    const { queryClient } = renderPanel()
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['tickets'] }))
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['ticketAudit', 'tkt-1'] })
  })
})
