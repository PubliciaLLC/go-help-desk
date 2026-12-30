import { useId } from 'react'
import { useQueries } from '@tanstack/react-query'
import { listTypes, listItems } from '@/api/admin'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Label } from '@/components/ui/label'
import { WebhookLayoutFields } from './WebhookLayoutFields'
import type { WebhookPayloadFormat, Priority, Category, Group, TicketType, TicketItem } from '@/api/types'
import { EVENTS, OPT_IN_EVENTS, FORMATS, isChatFormat, PRIORITIES, type FormState, hasConditions, withToggled, subscribedOf, pruneUnder } from '@/pages/admin/webhookForm'

// CheckGroup is one kind of condition: a legend and a checkbox per value.
function CheckGroup({
  legend,
  options,
  selected,
  onToggle,
}: {
  legend: string
  options: { value: string; label: string }[]
  selected: string[]
  onToggle: (value: string, on: boolean) => void
}) {
  return (
    <fieldset className="space-y-1">
      <legend className="text-xs font-medium text-fg-soft">{legend}</legend>
      <div className="grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-2 lg:grid-cols-3">
        {options.map((o) => (
          <label key={o.value} className="flex min-h-[24px] min-w-0 items-center gap-2 text-sm text-fg-soft">
            <input
              type="checkbox"
              checked={selected.includes(o.value)}
              onChange={(e) => onToggle(o.value, e.target.checked)}
            />
            <span className="min-w-0 wrap-anywhere">{o.label}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

export function WebhookFields({
  form,
  onChange,
  secretHint,
  categories,
  groups,
}: {
  form: FormState
  onChange: (f: FormState) => void
  secretHint: string
  categories: Category[] | undefined
  groups: Group[] | undefined
}) {
  const id = useId()

  // Types of the ticked categories (of every category while none is ticked, so a
  // types-only filter can be seen and edited), and items of the ticked types.
  // Loaded per category and per type, only for what is shown.
  const typeSources = form.categoryIds.length > 0 ? form.categoryIds : (categories ?? []).map((c) => c.id)
  const typeQueries = useQueries({
    queries: typeSources.map((cid) => ({
      queryKey: ['admin', 'categories', cid, 'types'],
      queryFn: () => listTypes(cid),
    })),
  })
  const types: TicketType[] = typeQueries.flatMap((q) => q.data ?? [])
  const itemQueries = useQueries({
    queries: form.typeIds.map((tid) => {
      const cid = types.find((t) => t.id === tid)?.category_id
      return {
        queryKey: ['admin', 'categories', cid, 'types', tid, 'items'],
        queryFn: () => listItems(cid as string, tid),
        enabled: cid !== undefined,
      }
    }),
  })
  const items: TicketItem[] = itemQueries.flatMap((q) => q.data ?? [])
  const typesLoaded = typeQueries.every((q) => q.isSuccess)
  const categoryName = (cid: string) => (categories ?? []).find((c) => c.id === cid)?.name ?? ''

  const typeOptions = [
    ...types.map((t) => ({ value: t.id, label: `${categoryName(t.category_id)} › ${t.name}${t.active ? '' : ' (inactive)'}` })),
    ...(typesLoaded ? form.typeIds
      .filter((tid) => !types.some((t) => t.id === tid))
      .map((tid) => ({ value: tid, label: 'Unlisted type' })) : []),
  ]
  const itemOptions = [
    ...items.map((i) => ({
      value: i.id,
      label: `${types.find((t) => t.id === i.type_id)?.name ?? ''} › ${i.name}${i.active ? '' : ' (inactive)'}`,
    })),
    ...form.itemIds
      .filter((iid) => !items.some((i) => i.id === iid) && itemQueries.every((q) => !q.isLoading))
      .map((iid) => ({ value: iid, label: 'Unlisted item' })),
  ]

  // A condition naming a category or group that is no longer in the list is
  // still shown, ticked, so it can be seen and unticked. Nothing is shown for
  // it while the list is loading, which would read as deleted.
  const categoryOptions = [
    ...(categories ?? []).map((c) => ({ value: c.id, label: c.active ? c.name : `${c.name} (inactive)` })),
    ...(categories === undefined ? [] : form.categoryIds
      .filter((cid) => !categories.some((c) => c.id === cid))
      .map((cid) => ({ value: cid, label: 'Deleted category' }))),
  ]
  const groupOptions = [
    ...(groups ?? []).map((g) => ({ value: g.id, label: g.name })),
    ...(groups === undefined ? [] : form.groupIds
      .filter((gid) => !groups.some((g) => g.id === gid))
      .map((gid) => ({ value: gid, label: 'Deleted group' }))),
  ]

  function toggle(event: string, on: boolean) {
    onChange({
      ...form,
      events: on ? [...form.events, event] : form.events.filter((e) => e !== event),
    })
  }

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        {form.urlMasked !== undefined ? (
          <>
            <p className="text-xs font-medium text-fg-soft">Webhook URL</p>
            <p className="break-all font-mono text-xs text-fg">{form.urlMasked}</p>
            <p className="text-xs text-fg-faint">The address is not shown to this sign-in, so it cannot be changed here.</p>
          </>
        ) : (
          <>
            <Label htmlFor={`${id}-url`} className="text-xs">Webhook URL</Label>
            <Input
              id={`${id}-url`}
              type="url"
              autoComplete="off"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              data-form-type="other"
              placeholder="https://hooks.example.com/services/…"
              value={form.url}
              onChange={(e) => onChange({ ...form, url: e.target.value })}
            />
          </>
        )}
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor={`${id}-format`} className="text-xs">Payload format</Label>
          <Select
            id={`${id}-format`}
            value={form.format}
            onChange={(e) => onChange({ ...form, format: e.target.value as WebhookPayloadFormat })}
          >
            {FORMATS.map((f) => (
              <option key={f.value} value={f.value}>{f.label}</option>
            ))}
          </Select>
          <p className="text-xs text-fg-faint">
            Raw sends ids only: the event name, ticket id and timestamp, no text or addresses. The others build a message for that service&apos;s incoming
            webhook.
          </p>
        </div>
        <div className="space-y-1">
          <Label htmlFor={`${id}-secret`} className="text-xs">Secret</Label>
          <Input
            id={`${id}-secret`}
            type="password"
            autoComplete="new-password"
            data-1p-ignore
            data-lpignore="true"
            data-bwignore="true"
            data-form-type="other"
            value={form.secret}
            onChange={(e) => onChange({ ...form, secret: e.target.value })}
          />
          <p className="text-xs text-fg-faint">{secretHint}</p>
        </div>
      </div>

      <fieldset className="space-y-2">
        <legend className="text-xs font-medium text-fg-soft">Events</legend>
        <div className="grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-2 lg:grid-cols-3">
          <label className="flex min-h-[24px] items-center gap-2 text-sm font-medium text-fg">
            <input
              type="checkbox"
              checked={form.all}
              onChange={(e) => onChange({ ...form, all: e.target.checked })}
            />
            <span>All events</span>
          </label>
          {EVENTS.map((e) => (
            <label key={e} className="flex min-h-[24px] items-center gap-2 text-sm text-fg-soft">
              <input
                type="checkbox"
                checked={form.all || form.events.includes(e)}
                disabled={form.all}
                onChange={(ev) => toggle(e, ev.target.checked)}
              />
              <span className="font-mono text-xs">{e}</span>
            </label>
          ))}
        </div>
        <p className="pt-1 text-xs text-fg-faint">
          Sent only when ticked, even with All events: they say who follows a ticket, by id.
        </p>
        <div className="grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-2 lg:grid-cols-3">
          {OPT_IN_EVENTS.map((e) => (
            <label key={e} className="flex min-h-[24px] items-center gap-2 text-sm text-fg-soft">
              <input
                type="checkbox"
                checked={form.events.includes(e)}
                onChange={(ev) => toggle(e, ev.target.checked)}
              />
              <span className="font-mono text-xs">{e}</span>
            </label>
          ))}
        </div>
      </fieldset>

      {isChatFormat(form.format) ? (
        <WebhookLayoutFields
          format={form.format}
          events={subscribedOf(form)}
          layouts={form.layouts}
          onChange={(layouts) => onChange({ ...form, layouts })}
        />
      ) : (
        <p className="text-xs text-fg-faint">Message layout applies to Slack, Teams and Discord.</p>
      )}

      <fieldset className="space-y-3">
        <legend className="text-xs font-medium text-fg-soft">Tickets</legend>
        <p className="text-xs text-fg-faint">
          Leave everything unticked to send for every ticket. Within a list any ticked value
          matches; every list with a tick must match. Group is the group the ticket is assigned to.
        </p>
        <CheckGroup
          legend="Category"
          options={categoryOptions}
          selected={form.categoryIds}
          onToggle={(v, on) => onChange(pruneUnder({ ...form, categoryIds: withToggled(form.categoryIds, v, on) }, types, items))}
        />
        {typeOptions.length > 0 && (
          <CheckGroup
            legend="Type"
            options={typeOptions}
            selected={form.typeIds}
            onToggle={(v, on) => onChange(pruneUnder({ ...form, typeIds: withToggled(form.typeIds, v, on) }, types, items))}
          />
        )}
        {itemOptions.length > 0 && (
          <CheckGroup
            legend="Item"
            options={itemOptions}
            selected={form.itemIds}
            onToggle={(v, on) => onChange({ ...form, itemIds: withToggled(form.itemIds, v, on) })}
          />
        )}
        <CheckGroup
          legend="Priority"
          options={PRIORITIES.map((p) => ({ value: p, label: p }))}
          selected={form.priorities}
          onToggle={(v, on) => onChange({ ...form, priorities: withToggled(form.priorities, v as Priority, on) })}
        />
        <CheckGroup
          legend="Group"
          options={groupOptions}
          selected={form.groupIds}
          onToggle={(v, on) => onChange({ ...form, groupIds: withToggled(form.groupIds, v, on) })}
        />
        <div className="space-y-1">
          <Label htmlFor={`${id}-send-for`} className="text-xs">Send for</Label>
          <Select
            id={`${id}-send-for`}
            // With nothing ticked the hook sends for every ticket, whatever was
            // picked before (filterOf drops invert), so show that.
            value={String(form.invert && hasConditions(form))}
            disabled={!hasConditions(form)}
            onChange={(e) => onChange({ ...form, invert: e.target.value === 'true' })}
          >
            <option value="false">Tickets that match</option>
            <option value="true">All other tickets</option>
          </Select>
        </div>
      </fieldset>
    </div>
  )
}
