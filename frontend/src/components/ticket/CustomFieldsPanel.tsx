import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listTicketCustomFields, putTicketCustomFields, resolveFieldsForCTI } from '@/api/tickets'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select } from '@/components/ui/select'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { FieldType, TicketFieldValue } from '@/api/types'
import { overLimit } from '@/lib/fieldLimits'

interface CustomFieldsPanelProps {
  ticketId: string
  categoryId: string
  typeId?: string
  itemId?: string
  isStaffOrAdmin: boolean
  // Fields locked once resolved (#603) are closed to this viewer now: the ticket
  // has been resolved and they are not an administrator. The page works it out from
  // the ticket; the server decides in any case and its refusal is shown.
  lockedClosed?: boolean
  // The ticket is open, so a field its place requires to resolve and that holds
  // nothing is marked as needed (#603). The server decides in any case and names
  // the fields when it refuses a resolve.
  resolveOpen?: boolean
}

// One line of the card. `editable` is the whole rule for what edit mode offers
// and what Save sends, so an inactive field can never end up in the request.
interface Row {
  id: string
  name: string
  type: FieldType
  options?: string[]
  // The longest value the server accepts, in characters.
  maxLength?: number
  value: string
  editable: boolean
  inactive: boolean
  // The field is for staff only (#603): the server sends it to no requester, and
  // staff are told so, so nobody types a note thinking the requester will read it.
  staffOnly: boolean
  // The field is locked once resolved (#603). Staff and administrators only.
  locked: boolean
  // The place requires a value before the ticket is resolved, and there is none
  // (#603). Staff and administrators only.
  neededToResolve: boolean
}

export function CustomFieldsPanel({
  ticketId,
  categoryId,
  typeId,
  itemId,
  isStaffOrAdmin,
  lockedClosed = false,
  resolveOpen = false,
}: CustomFieldsPanelProps) {
  const qc = useQueryClient()
  const { data: values, isLoading: valuesLoading, isError: valuesFailed } = useQuery<TicketFieldValue[]>({
    queryKey: ['customFields', ticketId],
    queryFn: () => listTicketCustomFields(ticketId),
  })
  // The values list holds only fields with a value. For staff, the ticket's own
  // fields, and the order they appear in, come from its classification, the same
  // call the new-ticket form makes: it is how an empty field gets filled in.
  // A requester edits nothing (1.3.0), so they need no list of fields: the values
  // come in display order and are all there is to show, and the call is not made
  // (`/tickets/fields` answers them only the rows their form shows, which is not
  // what this card is about).
  // Not ['ctiFields', ...]: the Categories page caches a single level's
  // assignments under that key, and sharing it would hand this card a partial list.
  const { data: resolved, isLoading: resolvedLoading, isError: resolvedFailed } = useQuery({
    queryKey: ['ctiFieldsResolved', categoryId, typeId, itemId],
    queryFn: () => resolveFieldsForCTI({ category_id: categoryId, type_id: typeId, item_id: itemId }),
    enabled: isStaffOrAdmin,
  })

  const [editValues, setEditValues] = useState<Record<string, string> | null>(null)
  const [saveError, setSaveError] = useState('')

  const saveMutation = useMutation({
    mutationFn: (changed: Record<string, string>) => putTicketCustomFields(ticketId, changed),
    onSuccess: () => {
      setEditValues(null)
      setSaveError('')
      qc.invalidateQueries({ queryKey: ['customFields', ticketId] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', ticketId] })
    },
    onError: (err) => setSaveError(extractError(err)),
  })

  // Wait for both, so staff do not see the card fill in field by field. A failed
  // resolve leaves `resolved` undefined and the card falls back to the values.
  if (valuesLoading || resolvedLoading) return null

  // Without the values every field looks empty, and Save would clear them all.
  // So a failed load offers nothing to edit, and says so.
  if (valuesFailed) {
    return isStaffOrAdmin ? (
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
            Custom Fields
          </CardTitle>
        </CardHeader>
        <CardContent>
          <p role="alert" className="text-xs text-danger-fg">Couldn't load custom fields.</p>
        </CardContent>
      </Card>
    ) : null
  }

  const held = new Map((values ?? []).map((v) => [v.field_def_id, v]))
  const rows: Row[] = []
  const placed = new Set<string>()

  // The resolver already returns category, then type, then item. Keep that order.
  for (const a of resolved ?? []) {
    // Skip a field attached at two levels after its first appearance; React
    // needs unique keys and the field is one value on the ticket.
    if (placed.has(a.field_def_id)) continue
    const v = held.get(a.field_def_id)
    const def = a.field_def
    const active = def ? def.active : true
    const locked = isStaffOrAdmin && (def?.locked_once_resolved ?? v?.locked_once_resolved ?? false)
    const value = v?.value ?? ''
    // Requesters see what holds a value. Staff also see active fields that are
    // empty, because that is the only way to fill them in; an inactive field
    // with no value has nothing to show or to do.
    if (!value && !(isStaffOrAdmin && active)) continue
    placed.add(a.field_def_id)
    rows.push({
      id: a.field_def_id,
      name: v?.field_name ?? def?.name ?? '',
      type: def?.field_type ?? v?.field_type ?? 'text',
      options: def?.options ?? v?.options,
      maxLength: def?.effective_max_length ?? v?.effective_max_length,
      value,
      editable: isStaffOrAdmin && active && !(locked && lockedClosed),
      inactive: !active,
      staffOnly: isStaffOrAdmin && (def?.staff_only ?? v?.staff_only ?? false),
      locked,
      neededToResolve: isStaffOrAdmin && resolveOpen && active && !!a.required_to_resolve && !value.trim(),
    })
  }
  // A value the ticket's classification no longer attaches comes last, in the
  // order the server returned it, and cannot be edited: the server refuses a
  // write to a field the ticket does not have. A requester's whole card is this
  // loop: their values, as the server ordered them, shown as `value` (the server
  // sends them no options, and nothing here reads any) and never editable.
  for (const v of values ?? []) {
    if (placed.has(v.field_def_id)) continue
    rows.push({
      id: v.field_def_id,
      name: v.field_name,
      type: v.field_type,
      options: isStaffOrAdmin ? v.options : undefined,
      maxLength: isStaffOrAdmin ? v.effective_max_length : undefined,
      value: v.value,
      editable: false,
      inactive: false,
      staffOnly: isStaffOrAdmin && (v.staff_only ?? false),
      locked: isStaffOrAdmin && (v.locked_once_resolved ?? false),
      // A field the ticket's classification no longer attaches gates nothing.
      neededToResolve: false,
    })
  }

  // A failed resolve leaves only the stored values, all read-only. Staff are told
  // why Edit is missing; a requester sees what they always did.
  const resolveNotice = resolvedFailed && isStaffOrAdmin
  if (rows.length === 0 && !resolveNotice) return null

  const canEdit = rows.some((r) => r.editable)

  // Only what differs from what is stored. The server checks every field it is
  // sent, so sending a field the staff member did not touch lets a stale value
  // (an option since retired, say) refuse a save that was about something else.
  function save() {
    const changed: Record<string, string> = {}
    for (const r of rows) {
      const next = editValues?.[r.id]
      if (r.editable && next !== undefined && next !== r.value) changed[r.id] = next
    }
    if (Object.keys(changed).length === 0) {
      setEditValues(null)
      setSaveError('')
      return
    }
    // Only what changed is held to the limit: a value already there, over a limit
    // lowered since, is left alone. maxlength counts UTF-16 units and a paste can
    // get past it, so the exact check is made here; the server holds the same one.
    for (const r of rows) {
      const tooLong = r.id in changed ? overLimit(r.name, changed[r.id], r.maxLength) : ''
      if (tooLong) {
        setSaveError(tooLong)
        return
      }
    }
    setSaveError('')
    saveMutation.mutate(changed)
  }

  function renderInput(r: Row) {
    const id = `custom-field-${r.id}`
    const current = editValues?.[r.id] ?? r.value
    const onChange = (val: string) =>
      setEditValues((prev) => ({ ...(prev ?? {}), [r.id]: val }))

    switch (r.type) {
      case 'textarea':
        return (
          <Textarea
            id={id}
            value={current}
            onChange={(e) => onChange(e.target.value)}
            rows={2}
            maxLength={r.maxLength}
            className="text-xs"
          />
        )
      case 'number':
        return (
          <Input
            id={id}
            type="number"
            value={current}
            onChange={(e) => onChange(e.target.value)}
            className="h-7 text-xs"
          />
        )
      case 'select':
        return (
          <Select
            id={id}
            value={current}
            onChange={(e) => onChange(e.target.value)}
            className="h-7 text-xs"
          >
            <option value="">—</option>
            {/* The options here are only those in use. A value the ticket holds
                that is not one of them was retired since: keep it as the current
                choice, but never offer it to pick. "(retired)" marks any held
                value missing from `options`, which also covers one stored before
                1.3 that was never an option. The ticket routes now carry
                `retired_options` (#626), so the two could be told apart; the card
                still does not, on purpose: either way the value is no longer
                offered, and the label says so. */}
            {r.value && !(r.options ?? []).includes(r.value) && (
              <option value={r.value} disabled>{r.value} (retired)</option>
            )}
            {(r.options ?? []).map((opt) => (
              <option key={opt} value={opt}>{opt}</option>
            ))}
          </Select>
        )
      default:
        return (
          <Input
            id={id}
            value={current}
            onChange={(e) => onChange(e.target.value)}
            maxLength={r.maxLength}
            className="h-7 text-xs"
          />
        )
    }
  }

  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between">
          <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
            Custom Fields
          </CardTitle>
          {canEdit && !editValues && (
            <button
              className="min-h-6 rounded px-2 py-1 text-xs text-link hover:underline"
              onClick={() => {
                const init: Record<string, string> = {}
                for (const r of rows) if (r.editable) init[r.id] = r.value
                setEditValues(init)
              }}
            >
              Edit
            </button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {rows.map((r) => (
          <div key={r.id} className="space-y-0.5">
            <Label htmlFor={`custom-field-${r.id}`} className="text-xs text-fg-faint wrap-anywhere">
              {r.name}
            </Label>
            {r.inactive && isStaffOrAdmin && (
              <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-fg-muted">Inactive</span>
            )}
            {r.staffOnly && (
              <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-fg-muted">Staff only</span>
            )}
            {r.locked && (
              <span className="ml-2 rounded bg-muted px-1.5 py-0.5 text-xs text-fg-muted">Locked once resolved</span>
            )}
            {r.neededToResolve && (
              <span className="ml-2 rounded bg-warning-soft px-1.5 py-0.5 text-xs text-warning-fg">Needed to resolve</span>
            )}
            {r.locked && lockedClosed && (
              <p className="text-xs text-fg-faint">Only an administrator can change it now.</p>
            )}
            {r.editable && editValues ? (
              renderInput(r)
            ) : (
              <p className="text-sm wrap-anywhere">{r.value || <span className="text-fg-faint">—</span>}</p>
            )}
          </div>
        ))}
        {canEdit && editValues && (
          <div className="flex gap-2 pt-1">
            <Button
              size="sm"
              className="h-7 text-xs"
              onClick={save}
              disabled={saveMutation.isPending}
            >
              {saveMutation.isPending ? 'Saving…' : 'Save'}
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="h-7 text-xs"
              onClick={() => { setEditValues(null); setSaveError('') }}
            >
              Cancel
            </Button>
          </div>
        )}
        {resolveNotice && (
          <p role="alert" className="text-xs text-danger-fg">
            Couldn't load this ticket's fields, so they can't be edited. Reload to try again.
          </p>
        )}
        {saveError && <p role="alert" className="text-xs text-danger-fg">{saveError}</p>}
      </CardContent>
    </Card>
  )
}
