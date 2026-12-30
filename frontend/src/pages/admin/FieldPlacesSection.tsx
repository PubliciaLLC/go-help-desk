import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listFieldPlacements, listCategories, listTypes, listItems } from '@/api/admin'
import { extractError } from '@/api/client'
import { TOUCH_SIZE } from '@/components/admin/touchTargets'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { Badge } from '@/components/ui/badge'
import { Spinner } from '@/components/ui/spinner'
import { FieldFormHint } from '@/pages/admin/FieldFormHint'
import { PlusIcon, XIcon } from 'lucide-react'
import type { FieldDef, FieldPlacement } from '@/api/types'
import { FIELDS_KEY, placesKey, invalidateForms, BTN_TOUCH, CHECK_LABEL, LABEL, type PlacePatch, scopeOf, createPlace, updatePlace, deletePlace, pathOf, isArchived } from '@/pages/admin/customFields'

// What the places add up to, in the words an administrator would use.
function describePlaces(places: FieldPlacement[]): string {
  const shown = places.filter((p) => p.visible_on_new)
  if (shown.length === 0) return 'Not shown on the new-ticket form.'
  const parts = shown.map((p) => {
    const where = p.scope_type === 'category' ? `${pathOf(p)} (any type)` : pathOf(p)
    return p.required_on_new ? `${where}, required` : where
  })
  return `Shown when a ticket is filed under ${parts.join(', or under ')}.`
}

// What Required to resolve adds up to: nothing to say when no place has it on.
function describeResolve(places: FieldPlacement[]): string {
  const gated = places.filter((p) => p.required_to_resolve)
  if (gated.length === 0) return ''
  const parts = gated.map((p) => (p.scope_type === 'category' ? `${pathOf(p)} (any type)` : pathOf(p)))
  return `Must hold a value before a ticket filed under ${parts.join(', or under ')} is resolved.`
}

// Which place the settings of an overlapping pair come from: the more specific
// one wins. Neither the API nor this page makes an overlap any more (#626), but a
// database written by 1.3.0-beta can hold one, so the page lists any that exist.
function overlapsBelow(p: FieldPlacement, all: FieldPlacement[]): FieldPlacement[] {
  return all.filter((q) => {
    if (q.id === p.id) return false
    if (p.scope_type === 'category') return q.scope_type !== 'category' && q.category.id === p.category.id
    if (p.scope_type === 'type') return q.scope_type === 'item' && q.type?.id === p.type?.id
    return false
  })
}

export function PlacesSection({ def, autoFocusAdd }: { def: FieldDef; autoFocusAdd: boolean }) {
  const qc = useQueryClient()
  // The hint under Show on new-ticket form, which each of its checkboxes names.
  const hintId = useId()
  const addRef = useRef<HTMLButtonElement>(null)
  const [focusOnMount] = useState(autoFocusAdd)
  const [formOpen, setFormOpen] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (focusOnMount) addRef.current?.focus()
  }, [focusOnMount])

  const placesQuery = useQuery({ queryKey: placesKey(def.id), queryFn: () => listFieldPlacements(def.id) })
  const places = placesQuery.data ?? []

  function refresh() {
    qc.invalidateQueries({ queryKey: [...FIELDS_KEY, def.id] })
    // The list's place_count for this row.
    qc.invalidateQueries({ queryKey: FIELDS_KEY, exact: true })
    invalidateForms(qc)
  }

  const toggleMutation = useMutation({
    mutationFn: ({ p, patch }: { p: FieldPlacement; patch: PlacePatch }) => updatePlace(scopeOf(p), p.id, patch),
    onSuccess: () => { setError(''); refresh() },
    onError: (err) => setError(extractError(err)),
  })
  const removeMutation = useMutation({
    mutationFn: (p: FieldPlacement) => deletePlace(scopeOf(p), p.id),
    onSuccess: () => { setError(''); refresh() },
    onError: (err) => setError(extractError(err)),
  })

  const showForm = formOpen || (placesQuery.isSuccess && places.length === 0)

  return (
    <div className="space-y-3">
      {placesQuery.isLoading && <Spinner />}
      {placesQuery.isError && <p role="alert" className="text-sm text-danger-fg">Could not load where this field appears.</p>}
      {placesQuery.isSuccess && places.length === 0 && <p className="text-sm text-fg-muted">Not on any form yet.</p>}

      {places.length > 0 && (
        <>
          <ul className="divide-y rounded-md border bg-card">
            {places.map((p) => {
              const path = pathOf(p)
              const below = overlapsBelow(p, places)
              return (
                <li key={p.id} className="px-3 py-2">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <span className="min-w-0 flex-1 basis-40 text-sm font-medium text-fg wrap-anywhere max-sm:order-1">
                      {path}
                      {isArchived(p) && <Badge variant="secondary" className="ml-2">Archived</Badge>}
                    </span>
                    <label className={`${CHECK_LABEL} max-sm:order-3 max-sm:basis-full pointer-coarse:justify-start`}>
                      {/* The place goes in the name so a screen reader can tell the rows apart. */}
                      <input
                        type="checkbox"
                        aria-label={`Show on new-ticket form at ${path}`}
                        aria-describedby={hintId}
                        checked={p.visible_on_new}
                        onChange={(e) => toggleMutation.mutate({ p, patch: { visible_on_new: e.target.checked } })}
                      />
                      Show on new-ticket form
                    </label>
                    <label className={`${CHECK_LABEL} max-sm:order-4 max-sm:basis-full pointer-coarse:justify-start`}>
                      <input
                        type="checkbox"
                        aria-label={`Required at ${path}`}
                        checked={p.required_on_new}
                        // Required only means anything on a form the field is shown on.
                        disabled={!p.visible_on_new}
                        onChange={(e) => toggleMutation.mutate({ p, patch: { required_on_new: e.target.checked } })}
                      />
                      Required
                    </label>
                    <label className={`${CHECK_LABEL} max-sm:order-4 max-sm:basis-full pointer-coarse:justify-start`}>
                      <input
                        type="checkbox"
                        aria-label={`Required to resolve at ${path}`}
                        checked={p.required_to_resolve ?? false}
                        // Not tied to the form: a field kept off the new-ticket form can
                        // still be needed to resolve a ticket.
                        onChange={(e) => toggleMutation.mutate({ p, patch: { required_to_resolve: e.target.checked } })}
                      />
                      Required to resolve
                    </label>
                    {/* Only a category's own place: the fields a guest is offered are the category's, even when guests are shown a Type and Item (#711). */}
                    {p.scope_type === 'category' && (
                      <label className={`${CHECK_LABEL} max-sm:order-4 max-sm:basis-full pointer-coarse:justify-start`}>
                        <input
                          type="checkbox"
                          aria-label={`Offer to guests at ${path}`}
                          checked={p.visible_to_guests ?? false}
                          // Offered only while shown on the form; one already on stays
                          // enabled so it can be turned off. Never for a staff-only field.
                          disabled={def.staff_only ? !p.visible_to_guests : !p.visible_on_new && !p.visible_to_guests}
                          onChange={(e) => toggleMutation.mutate({ p, patch: { visible_to_guests: e.target.checked } })}
                        />
                        Offer to guests
                      </label>
                    )}
                    <button
                      type="button"
                      aria-label={`Remove ${path}`}
                      onClick={() => removeMutation.mutate(p)}
                      disabled={removeMutation.isPending}
                      className={`rounded text-fg-faint hover:text-danger-fg max-sm:order-2 ${TOUCH_SIZE}`}
                    >
                      <XIcon aria-hidden="true" className="h-4 w-4" />
                    </button>
                  </div>
                  {below.length > 0 && (
                    <p className="mt-1 text-xs text-warning-fg wrap-anywhere">
                      Overlaps {below.map(pathOf).join(', ')}, where that place's settings apply.
                    </p>
                  )}
                </li>
              )
            })}
          </ul>
          <FieldFormHint id={hintId} />
          {def.staff_only && places.some((p) => p.scope_type === 'category') && (
            <p className="text-xs text-fg-faint">Guests are never offered a staff-only field.</p>
          )}
          <p className="text-sm text-fg-muted wrap-anywhere">{describePlaces(places)}</p>
          {describeResolve(places) && <p className="text-sm text-fg-muted wrap-anywhere">{describeResolve(places)}</p>}
          {def.locked_once_resolved && places.some((p) => p.required_to_resolve) && (
            <p className="text-sm text-fg-muted wrap-anywhere">
              Locked once resolved as well: on a ticket that was resolved (before or after this was turned on) and then
              reopened with this field empty, staff can neither fill it in nor resolve the ticket, and only an administrator
              can fill it in.
            </p>
          )}
          {places.some((p) => p.scope_type === 'item' && p.visible_on_new) && (
            <p className="text-sm text-fg-muted">
              Requesters see this field only while Show Items to registered users is on (System, General, Tickets). For
              internal data, set Who sees it to Staff only.
            </p>
          )}
        </>
      )}
      {error && <p role="alert" className="text-sm text-danger-fg wrap-anywhere">{error}</p>}

      <Button
        ref={addRef}
        type="button"
        size="sm"
        variant="outline"
        className={BTN_TOUCH}
        aria-expanded={showForm}
        onClick={() => setFormOpen(true)}
      >
        <PlusIcon aria-hidden="true" className="mr-1 h-3.5 w-3.5" /> Add a place
      </Button>

      {showForm && (
        <AddPlaceForm
          def={def}
          places={places}
          onAdded={refresh}
          onCancel={places.length > 0 ? () => setFormOpen(false) : undefined}
        />
      )}
    </div>
  )
}

interface Candidate { categoryId: string; typeId: string; itemId: string }

// Why a place cannot be added, or null. An existing place that covers the
// candidate, or is the candidate, makes it pointless; one below it would overlap.
function conflictFor(c: Candidate, places: FieldPlacement[]): string | null {
  for (const p of places) {
    if (c.itemId) {
      if (p.item?.id === c.itemId || (p.scope_type === 'type' && p.type?.id === c.typeId) || (p.scope_type === 'category' && p.category.id === c.categoryId)) {
        return 'already attached'
      }
    } else if (c.typeId) {
      if ((p.scope_type === 'type' && p.type?.id === c.typeId) || (p.scope_type === 'category' && p.category.id === c.categoryId)) {
        return 'already attached'
      }
      if (p.scope_type === 'item' && p.type?.id === c.typeId) return `overlaps ${pathOf(p)}`
    } else {
      if (p.scope_type === 'category' && p.category.id === c.categoryId) return 'already attached'
      if (p.scope_type !== 'category' && p.category.id === c.categoryId) return `overlaps ${pathOf(p)}`
    }
  }
  return null
}

function AddPlaceForm({
  def, places, onAdded, onCancel,
}: {
  def: FieldDef
  places: FieldPlacement[]
  onAdded: () => void
  onCancel?: () => void
}) {
  const ids = useId()
  const [cand, setCand] = useState<Candidate>({ categoryId: '', typeId: '', itemId: '' })
  const [show, setShow] = useState(true)
  const [required, setRequired] = useState(false)

  const { data: categories = [] } = useQuery({ queryKey: ['admin', 'categories'], queryFn: listCategories })
  const { data: types = [] } = useQuery({
    queryKey: ['admin', 'types', cand.categoryId],
    queryFn: () => listTypes(cand.categoryId),
    enabled: !!cand.categoryId,
  })
  const { data: items = [] } = useQuery({
    queryKey: ['admin', 'items', cand.categoryId, cand.typeId],
    queryFn: () => listItems(cand.categoryId, cand.typeId),
    enabled: !!cand.categoryId && !!cand.typeId,
  })

  const addMutation = useMutation({
    mutationFn: () =>
      createPlace(
        { categoryId: cand.categoryId, typeId: cand.typeId || undefined, itemId: cand.itemId || undefined },
        { field_def_id: def.id, visible_on_new: show, required_on_new: required && show },
      ),
    onSuccess: () => {
      setCand({ categoryId: '', typeId: '', itemId: '' })
      setShow(true)
      setRequired(false)
      onAdded()
    },
  })

  const conflict = cand.categoryId ? conflictFor(cand, places) : null
  const suffix = (reason: string | null) => (reason ? ` — ${reason}` : '')
  const archived = (active: boolean) => (active ? '' : ' (archived)')

  return (
    <div role="group" aria-label="Add a place" className="space-y-3 rounded-md border bg-card p-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <label htmlFor={`${ids}-cat`} className={LABEL}>Category</label>
          <Select
            id={`${ids}-cat`}
            value={cand.categoryId}
            onChange={(e) => setCand({ categoryId: e.target.value, typeId: '', itemId: '' })}
            className="pointer-coarse:h-11"
          >
            <option value="">Choose a category…</option>
            {categories.map((c) => {
              const taken = places.some((p) => p.scope_type === 'category' && p.category.id === c.id)
              return (
                <option key={c.id} value={c.id} disabled={taken}>
                  {c.name}{archived(c.active)}{suffix(taken ? 'already attached' : null)}
                </option>
              )
            })}
          </Select>
        </div>
        {cand.categoryId && (
          <div className="space-y-1">
            <label htmlFor={`${ids}-type`} className={LABEL}>Type</label>
            <Select
              id={`${ids}-type`}
              value={cand.typeId}
              onChange={(e) => setCand({ ...cand, typeId: e.target.value, itemId: '' })}
              className="pointer-coarse:h-11"
            >
              {(() => {
                const why = conflictFor({ ...cand, typeId: '', itemId: '' }, places)
                return <option value="" disabled={!!why}>Whole category{suffix(why)}</option>
              })()}
              {types.map((t) => {
                const why = places.some((p) => (p.scope_type === 'type' && p.type?.id === t.id) || (p.scope_type === 'category' && p.category.id === cand.categoryId))
                  ? 'already attached' : null
                return (
                  <option key={t.id} value={t.id} disabled={!!why}>{t.name}{archived(t.active)}{suffix(why)}</option>
                )
              })}
            </Select>
          </div>
        )}
        {cand.categoryId && cand.typeId && (
          <div className="space-y-1">
            <label htmlFor={`${ids}-item`} className={LABEL}>Item</label>
            <Select
              id={`${ids}-item`}
              value={cand.itemId}
              onChange={(e) => setCand({ ...cand, itemId: e.target.value })}
              className="pointer-coarse:h-11"
            >
              {(() => {
                const why = conflictFor({ ...cand, itemId: '' }, places)
                return <option value="" disabled={!!why}>Whole type{suffix(why)}</option>
              })()}
              {items.map((i) => {
                const why = places.some((p) => p.item?.id === i.id) ? 'already attached' : null
                return (
                  <option key={i.id} value={i.id} disabled={!!why}>{i.name}{archived(i.active)}{suffix(why)}</option>
                )
              })}
            </Select>
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <label className={CHECK_LABEL}>
          <input type="checkbox" checked={show} onChange={(e) => setShow(e.target.checked)} />
          Show on new-ticket form
        </label>
        <label className={CHECK_LABEL}>
          <input type="checkbox" checked={required} disabled={!show} onChange={(e) => setRequired(e.target.checked)} />
          Required
        </label>
      </div>

      {conflict && <p className="text-xs text-warning-fg wrap-anywhere">That place is {conflict}. Choose another.</p>}
      {addMutation.isError && <p role="alert" className="text-sm text-danger-fg">{extractError(addMutation.error)}</p>}
      <div className="flex gap-2">
        <Button size="sm" className={BTN_TOUCH} onClick={() => addMutation.mutate()} disabled={!cand.categoryId || !!conflict || addMutation.isPending}>
          Add
        </Button>
        {onCancel && <Button size="sm" variant="outline" className={BTN_TOUCH} onClick={onCancel}>Cancel</Button>}
      </div>
    </div>
  )
}
