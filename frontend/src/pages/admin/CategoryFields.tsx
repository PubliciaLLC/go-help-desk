import { useState, useId } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { listFieldDefs } from '@/api/admin'
import { createPlace, updatePlace, deletePlace, listPlaces, type PlacePatch, type Scope } from '@/pages/admin/customFields'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { TOUCH_SIZE, ROW_BTN } from '@/components/admin/touchTargets'
import { FieldFormHint } from '@/pages/admin/FieldFormHint'
import { PlusIcon, XIcon, SlidersIcon } from 'lucide-react'
import type { Assignment } from '@/api/types'

// ── Fields subsection ─────────────────────────────────────────────────────────


const FIELD_CHECK = `inline-flex cursor-pointer select-none items-center gap-2 text-fg-soft ${TOUCH_SIZE}`
const fieldName = (a: Assignment) => a.field_def?.name ?? a.field_def_id

export function FieldsSubsection({ scope }: { scope: Scope }) {
  const qc = useQueryClient()
  // The hint under Show on new-ticket form, which each of its checkboxes names.
  const hintId = useId()
  const [addingField, setAddingField] = useState(false)
  const [selectedDefId, setSelectedDefId] = useState('')

  const { categoryId, typeId, itemId } = scope
  const queryKey = ['ctiFields', categoryId, ...(typeId ? [typeId] : []), ...(itemId ? [itemId] : [])]

  const { data: assignments = [] } = useQuery<Assignment[]>({
    queryKey,
    queryFn: () => listPlaces(scope),
  })

  const { data: allDefs = [] } = useQuery({
    queryKey: ['admin', 'custom-fields'],
    queryFn: listFieldDefs,
    enabled: addingField,
  })

  const assignedDefIds = new Set(assignments.map((a) => a.field_def_id))
  const available = allDefs.filter((d) => d.active && !assignedDefIds.has(d.id))

  // The new-ticket form and the ticket page cache the resolved list under their
  // own key (the one above holds a single level), and the Custom Fields page
  // keeps each field's place count and places under ['admin', 'custom-fields'],
  // so a change here clears all three.
  function invalidateAssignments() {
    qc.invalidateQueries({ queryKey })
    qc.invalidateQueries({ queryKey: ['ctiFieldsResolved'] })
    qc.invalidateQueries({ queryKey: ['admin', 'custom-fields'] })
  }

  const addMutation = useMutation({
    mutationFn: () => {
      const input = { field_def_id: selectedDefId, sort_order: assignments.length + 1, visible_on_new: true, required_on_new: false }
      return createPlace(scope, input)
    },
    onSuccess: () => {
      setAddingField(false)
      setSelectedDefId('')
      invalidateAssignments()
    },
  })

  const removeMutation = useMutation({
    mutationFn: (assignmentId: string) => deletePlace(scope, assignmentId),
    onSuccess: invalidateAssignments,
  })
  const removeError = removeMutation.isError ? extractError(removeMutation.error) : ''

  const toggleMutation = useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: PlacePatch }) =>
      updatePlace(scope, id, patch),
    onSuccess: invalidateAssignments,
  })
  const addError = addMutation.isError ? extractError(addMutation.error) : ''
  const toggleError = toggleMutation.isError ? extractError(toggleMutation.error) : ''

  if (assignments.length === 0 && !addingField) {
    return (
      <div className="px-3 py-2 border-t border-border">
        <div className="flex items-center gap-1.5 mb-1">
          <SlidersIcon className="h-3 w-3 text-fg-faint" />
          <span className="text-xs font-semibold uppercase tracking-wide text-fg-faint">Fields</span>
        </div>
        <button
          onClick={() => setAddingField(true)}
          className="inline-flex items-center gap-1 rounded-full border border-dashed border-border-strong px-2.5 py-0.5 text-xs text-fg-faint hover:border-info-border hover:text-link"
        >
          <PlusIcon className="h-3 w-3" /> Assign field
        </button>
      </div>
    )
  }

  return (
    <div className="px-3 py-2 border-t border-border">
      <div className="flex items-center gap-1.5 mb-2">
        <SlidersIcon className="h-3 w-3 text-fg-faint" />
        <span className="text-xs font-semibold uppercase tracking-wide text-fg-faint">Fields</span>
      </div>
      <p className="mb-2 text-xs text-fg-faint">Order is set on Custom Fields.</p>
      <FieldFormHint id={hintId} />
      {removeError && <p role="alert" className="mb-2 text-xs text-danger-fg">{removeError}</p>}
      {toggleError && <p role="alert" className="mb-2 text-xs text-danger-fg">{toggleError}</p>}
      {addError && <p role="alert" className="mb-2 text-xs text-danger-fg">{addError}</p>}
      <div className="space-y-1">
        {(assignments as Assignment[]).map((a) => (
          <div key={a.id} className="group flex flex-wrap items-center gap-x-4 gap-y-1 rounded px-2 py-1 hover:bg-subtle text-xs">
            <span className="min-w-0 flex-1 basis-40 font-medium text-fg-soft wrap-anywhere">
              <Link
                to="/admin/custom-fields"
                search={{ field: a.field_def_id }}
                className="rounded text-link hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                {a.field_def?.name ?? a.field_def_id}
              </Link>
              <span className="ml-1.5 text-fg-faint font-normal">{a.field_def?.field_type}</span>
            </span>
            <label className={FIELD_CHECK}>
              {/* The field goes in the name so a screen reader can tell the rows apart. */}
              <input
                type="checkbox"
                aria-label={`Show on new-ticket form for ${fieldName(a)}`}
                aria-describedby={hintId}
                checked={a.visible_on_new}
                onChange={(e) => toggleMutation.mutate({ id: a.id, patch: { visible_on_new: e.target.checked } })}
                className="h-3 w-3"
              />
              Show on new-ticket form
            </label>
            <label className={FIELD_CHECK}>
              <input
                type="checkbox"
                aria-label={`Required for ${fieldName(a)}`}
                checked={a.required_on_new}
                // Required only means anything on a form the field is shown on.
                disabled={!a.visible_on_new}
                onChange={(e) => toggleMutation.mutate({ id: a.id, patch: { required_on_new: e.target.checked } })}
                className="h-3 w-3"
              />
              Required
            </label>
            <label className={FIELD_CHECK}>
              <input
                type="checkbox"
                aria-label={`Required to resolve for ${fieldName(a)}`}
                checked={a.required_to_resolve ?? false}
                onChange={(e) => toggleMutation.mutate({ id: a.id, patch: { required_to_resolve: e.target.checked } })}
                className="h-3 w-3"
              />
              Required to resolve
            </label>
            {!typeId && (
              <label className={FIELD_CHECK}>
                <input
                  type="checkbox"
                  aria-label={`Offer to guests for ${fieldName(a)}`}
                  checked={a.visible_to_guests ?? false}
                  // Guests are offered a field only while it is on the form, so it
                  // cannot be switched on for one that is not. A box already on
                  // stays enabled, so it can still be turned off.
                  disabled={a.field_def?.staff_only ? !a.visible_to_guests : !a.visible_on_new && !a.visible_to_guests}
                  onChange={(e) => toggleMutation.mutate({ id: a.id, patch: { visible_to_guests: e.target.checked } })}
                  className="h-3 w-3"
                />
                Offer to guests
                {a.field_def?.staff_only && <span className="text-fg-faint">Staff only: never offered to guests.</span>}
              </label>
            )}
            <button
              onClick={() => removeMutation.mutate(a.id)}
              className={`${ROW_BTN} hover:text-danger-fg`}
              title="Remove assignment"
            >
              <XIcon className="h-3.5 w-3.5" />
            </button>
          </div>
        ))}
        {addingField ? (
          <div className="flex items-center gap-1.5 pt-1">
            <select
              autoFocus
              className="rounded border border-border-strong bg-background px-2 py-0.5 text-xs focus:outline-none focus:ring-1 focus:ring-ring"
              value={selectedDefId}
              onChange={(e) => setSelectedDefId(e.target.value)}
            >
              <option value="">Select field…</option>
              {available.map((d) => (
                <option key={d.id} value={d.id}>{d.name} ({d.field_type})</option>
              ))}
            </select>
            <Button
              size="sm"
              className="h-6 px-2 text-xs"
              onClick={() => addMutation.mutate()}
              disabled={!selectedDefId || addMutation.isPending}
            >
              Assign
            </Button>
            <Button
              size="sm"
              variant="ghost"
              className="h-6 px-2 text-xs"
              onClick={() => { setAddingField(false); setSelectedDefId('') }}
            >
              Cancel
            </Button>
          </div>
        ) : (
          <button
            onClick={() => setAddingField(true)}
            className="inline-flex items-center gap-1 rounded-full border border-dashed border-border-strong px-2.5 py-0.5 text-xs text-fg-faint hover:border-info-border hover:text-link"
          >
            <PlusIcon className="h-3 w-3" /> Assign field
          </button>
        )}
      </div>
    </div>
  )
}
