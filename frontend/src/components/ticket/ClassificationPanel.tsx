import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listPublicCategories, listPublicTypes, listPublicItems, updateTicket } from '@/api/tickets'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select } from '@/components/ui/select'
import { Label } from '@/components/ui/label'
import { CtiDescription } from '@/components/ticket/CtiDescription'
import type { Category, TicketType, TicketItem } from '@/api/types'

// options renders one tier's <option>s: every row, so staff still SEE archived
// ones, but an archived row is labelled "(archived)" and disabled. The exception
// is the row this ticket already carries: it stays enabled, so the ticket can
// keep where it is.
//
// Two questions were being answered by one filter. "What may staff classify NEW
// work under" is active only (the server refuses anything else, #421). "May
// this ticket keep the classification it already has" is a different question,
// and the answer has to be yes: otherwise a ticket filed under a category that
// was retired afterwards could be moved OUT of it but never left where it was,
// and editing its Type alone would quietly strip its Category. A level that is
// unchanged is not re-checked by the server.
function options<T extends { id: string; name: string; active: boolean }>(rows: T[], current?: string | null) {
  return rows.map((r) => (
    <option key={r.id} value={r.id} disabled={!r.active && r.id !== current}>
      {r.active ? r.name : `${r.name} (archived)`}
    </option>
  ))
}

export interface ClassificationPanelProps {
  ticketId: string
  categoryId: string
  typeId?: string | null
  itemId?: string | null
  canEdit: boolean
  // Resolved or Closed: classification only happens to open tickets, and the
  // server answers 409 ticket_closed. Read-only, with the reason, rather than an
  // Edit that can only fail.
  locked?: boolean
}

/**
 * The Category/Type/Item panel on a ticket.
 *
 * Extracted from TicketDetailPage, which held this alongside the reply
 * composer, the timeline and four lifecycle mutations in one 676-line
 * component. Nothing here is shared with the rest of that page: the three
 * queries, the five pieces of edit state and the mutation are used by this
 * panel and nothing else, which is what made it the first thing to lift out.
 *
 * It owns its own edit state rather than taking it from the parent. CTI is
 * three dependent dropdowns — picking a Category invalidates the chosen Type,
 * and a Type invalidates the Item — and that cascade is only coherent if one
 * component owns all three.
 */
export function ClassificationPanel({ ticketId, categoryId, typeId, itemId, canEdit, locked = false }: ClassificationPanelProps) {
  const qc = useQueryClient()

  const [editing, setEditing] = useState(false)
  const [draftCategory, setDraftCategory] = useState('')
  const [draftType, setDraftType] = useState('')
  const [draftItem, setDraftItem] = useState('')
  const [error, setError] = useState('')

  const { data: categories = [] } = useQuery<Category[]>({
    queryKey: ['public-categories'],
    queryFn: listPublicCategories,
  })

  // While editing, the lists follow the draft selection; otherwise they follow
  // the ticket, so the display names below resolve.
  const activeCategory = draftCategory || categoryId
  const { data: types = [] } = useQuery<TicketType[]>({
    queryKey: ['public-types', activeCategory],
    queryFn: () => listPublicTypes(activeCategory),
    enabled: !!activeCategory,
  })

  // The draft alone while editing: falling back to the ticket's type would offer
  // its items under "— none —" or under another category.
  const activeType = editing ? draftType : (typeId ?? '')
  const { data: items = [] } = useQuery<TicketItem[]>({
    queryKey: ['public-items', activeCategory, activeType],
    queryFn: () => listPublicItems(activeCategory, activeType),
    // Only where there is a use for the list: to name the item the ticket has, or
    // to pick one. A requester's ticket carries no item_id while Items is not
    // shown to them (#711), and they cannot edit, so the answer would be empty.
    enabled: !!activeType && (canEdit || !!itemId),
  })

  const mutation = useMutation({
    mutationFn: () => updateTicket(ticketId, {
      category_id: draftCategory || categoryId,
      // Empty means "cleared", which is null on the wire — not omitted, which
      // would leave the existing value alone.
      type_id: draftType || null,
      item_id: draftItem || null,
    }),
    onSuccess: () => {
      setEditing(false)
      setError('')
      qc.invalidateQueries({ queryKey: ['ticket', ticketId] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', ticketId] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
      // Recategorizing changes which canned responses are in scope.
      qc.invalidateQueries({ queryKey: ['ticket-canned-responses', ticketId] })
    },
    onError: (err) => setError(extractError(err)),
  })

  function startEdit() {
    setDraftCategory(categoryId ?? '')
    setDraftType(typeId ?? '')
    setDraftItem(itemId ?? '')
    setError('')
    setEditing(true)
  }

  // Ids are scoped to the ticket so two panels on one page cannot collide.
  const categorySelectId = `cti-category-${ticketId}`
  const typeSelectId = `cti-type-${ticketId}`
  const itemSelectId = `cti-item-${ticketId}`
  const descriptionId = `cti-description-${ticketId}`

  // These resolve against the lists above, which for staff now include
  // archived rows. Before, a ticket filed under a category that had since
  // been retired showed "—" in the sidebar: the id was real, the row was
  // simply missing from an active-only list.
  const categoryName = categories.find((c) => c.id === categoryId)?.name
  const typeName = types.find((t) => t.id === typeId)?.name
  const itemName = items.find((i) => i.id === itemId)?.name

  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between">
          <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
            Classification
          </CardTitle>
          {canEdit && !locked && !editing && (
            <button
              className="min-h-6 rounded px-2 py-1 text-xs text-link hover:underline"
              onClick={startEdit}
            >
              Edit
            </button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        {editing ? (
          <div className="space-y-2">
            {/* The selectors and their description are one child, so an empty description adds no gap. */}
            <div>
              <div className="space-y-2">
                <div className="space-y-0.5">
                  <Label htmlFor={categorySelectId} className="text-xs text-fg-faint">Category</Label>
                  <Select
                    id={categorySelectId}
                    aria-describedby={descriptionId}
                    className="h-7 text-xs w-full"
                    value={draftCategory}
                    onChange={(e) => { setDraftCategory(e.target.value); setDraftType(''); setDraftItem('') }}
                  >
                    <option value="">— select —</option>
                    {options(categories, categoryId)}
                  </Select>
                </div>
                {types.length > 0 && (
                  <div className="space-y-0.5">
                    <Label htmlFor={typeSelectId} className="text-xs text-fg-faint">Type</Label>
                    <Select
                      id={typeSelectId}
                      aria-describedby={descriptionId}
                      className="h-7 text-xs w-full"
                      value={draftType}
                      onChange={(e) => { setDraftType(e.target.value); setDraftItem('') }}
                    >
                      <option value="">— none —</option>
                      {options(types, typeId)}
                    </Select>
                  </div>
                )}
                {items.length > 0 && (
                  <div className="space-y-0.5">
                    <Label htmlFor={itemSelectId} className="text-xs text-fg-faint">Item</Label>
                    <Select
                      id={itemSelectId}
                      aria-describedby={descriptionId}
                      className="h-7 text-xs w-full"
                      value={draftItem}
                      onChange={(e) => setDraftItem(e.target.value)}
                    >
                      <option value="">— none —</option>
                      {options(items, itemId)}
                    </Select>
                  </div>
                )}
              </div>
              <CtiDescription
                id={descriptionId}
                category={categories.find((c) => c.id === draftCategory)}
                type={types.find((t) => t.id === draftType)}
                item={items.find((i) => i.id === draftItem)}
              />
            </div>
            {error && <p role="alert" className="text-xs text-danger-fg">{error}</p>}
            <div className="flex gap-2 pt-1">
              <Button
                size="sm"
                className="h-7 text-xs"
                onClick={() => mutation.mutate()}
                disabled={mutation.isPending || !draftCategory}
              >
                {mutation.isPending ? 'Saving…' : 'Save'}
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                onClick={() => { setEditing(false); setError('') }}
              >
                Cancel
              </Button>
            </div>
          </div>
        ) : (
          <>
            {canEdit && locked && (
              <p className="text-xs text-fg-faint">
                Classification is locked on a Resolved or Closed ticket.
              </p>
            )}
            <div className="flex justify-between gap-2">
              <span className="text-fg-faint">Category</span>
              <span className="min-w-0 text-right text-xs font-medium wrap-anywhere">{categoryName ?? '—'}</span>
            </div>
            {typeId && (
              <div className="flex justify-between gap-2">
                <span className="text-fg-faint">Type</span>
                <span className="min-w-0 text-right text-xs wrap-anywhere">{typeName ?? '—'}</span>
              </div>
            )}
            {itemId && (
              <div className="flex justify-between gap-2">
                <span className="text-fg-faint">Item</span>
                <span className="min-w-0 text-right text-xs wrap-anywhere">{itemName ?? '—'}</span>
              </div>
            )}
          </>
        )}
      </CardContent>
    </Card>
  )
}
