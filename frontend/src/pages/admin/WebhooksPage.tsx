import { Fragment, useId, useState } from 'react'
import { useQuery, useQueries, useMutation, useQueryClient } from '@tanstack/react-query'
import { listWebhooks, createWebhook, updateWebhook, deleteWebhook, reapproveWebhook, listWebhookDeliveries, redeliverWebhook, listCategories, listGroups, listTypes, listItems } from '@/api/admin'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Label } from '@/components/ui/label'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Spinner } from '@/components/ui/spinner'
import { WebhookLayoutFields, type ChatFormat } from './WebhookLayoutFields'
import { PlusIcon, PencilIcon, Trash2Icon } from 'lucide-react'
import type { WebhookConfig, WebhookPayloadFormat, WebhookDelivery, WebhookDeliveryRecord, WebhookFilter, WebhookMessageLayouts, Priority, Category, Group, TicketType, TicketItem } from '@/api/types'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'

// What the server accepts (notify.WebhookEvents, the OpenAPI WebhookEvent enum):
// the ordinary events, which "All events" covers. The two opt-in events are
// listed apart, below. "*" is sent for "all events"; the server refuses an
// empty list. The SLA events (#670) are ordinary, so they sit here.
const EVENTS = [
  'ticket.created',
  'ticket.assigned',
  'ticket.status_changed',
  'ticket.replied',
  'ticket.note_added',
  'ticket.resolved',
  'ticket.closed',
  'ticket.reopened',
  'ticket.linked',
  'ticket.priority_changed',
  'ticket.classified',
  'ticket.unlinked',
  'ticket.attachment_added',
  'sla.breached',
  'sla.at_risk',
] as const

// The events a hook gets only if it lists them by name (notification.OptInWebhookEvents):
// "All events" does not include them. Who follows a ticket is personal, and
// the follow audit that staff may not see by default would be public the
// moment a hook subscribed to everything.
const OPT_IN_EVENTS = ['ticket.followed', 'ticket.unfollowed'] as const
const isOptIn = (e: string) => (OPT_IN_EVENTS as readonly string[]).includes(e)

// notify.Formats, in the same order. The values are what the API stores; the
// labels are what an operator recognises.
const FORMATS: { value: WebhookPayloadFormat; label: string }[] = [
  { value: 'raw', label: 'Raw JSON' },
  { value: 'slack', label: 'Slack' },
  { value: 'teams', label: 'Microsoft Teams' },
  { value: 'discord', label: 'Discord' },
  { value: 'jira', label: 'Jira Automation' },
]

// The formats a message layout (#697) applies to.
const isChatFormat = (f: WebhookPayloadFormat): f is ChatFormat => f === 'slack' || f === 'teams' || f === 'discord'

const formatLabel = (f: string) => FORMATS.find((x) => x.value === f)?.label ?? f

// The priorities a filter can name, in the order the other lists show them.
const PRIORITIES: Priority[] = ['critical', 'high', 'medium', 'low']

const FAILURE_LABEL: Record<string, string> = {
  timeout: 'timed out', dns: 'host not found', tls: 'TLS error',
  blocked_address: 'blocked address', connection: 'connection failed', other: 'error',
}

function LastDelivery({ d }: { d: WebhookDelivery | null | undefined }) {
  if (d == null) return <span className="text-xs text-fg-faint">No deliveries yet</span>
  const ok = d.error === ''
  const what = ok || d.error === 'http_status' ? String(d.status) : (FAILURE_LABEL[d.error] ?? 'error')
  return (
    <div className="space-y-0.5">
      <span className={ok
        ? 'rounded bg-success-soft px-1.5 py-0.5 text-xs text-success-fg-strong'
        : 'rounded bg-danger-soft px-1.5 py-0.5 text-xs text-danger-fg-strong'}>
        {ok ? 'Delivered' : 'Failing'} · {what}
      </span>
      <time dateTime={d.at} className="block text-xs text-fg-faint">
        {new Date(d.at).toLocaleString()}
      </time>
    </div>
  )
}

// ── Form state ────────────────────────────────────────────────────────────────

// "All events" is its own flag rather than a "*" entry in the set, so there is
// no state in which "*" and an ordinary event are both selected. The opt-in
// events are the exception: they are listed by name beside "*", because "*"
// does not cover them. With "All events" ticked, events holds only those.
interface FormState {
  url: string
  // Set when the server sent the hook without its address (only a signed-in
  // session is sent it, and this page is one, so this is defensive): the masked
  // form is shown, read-only, and no `url` is sent on save, which leaves it as it is.
  urlMasked?: string
  secret: string
  format: WebhookPayloadFormat
  all: boolean
  events: string[]
  // The ticket filter (#413), as the form holds it.
  categoryIds: string[]
  priorities: Priority[]
  groupIds: string[]
  typeIds: string[]
  itemIds: string[]
  invert: boolean
  // Whether the hook had a filter when the form opened. An edit that clears
  // every condition must still send the empty filter, or the stored one stays.
  hadFilter: boolean
  // Per-event message layouts (#697). Kept whatever the format: a layout stored
  // on a raw or Jira hook does nothing and is there if the format changes back.
  layouts: WebhookMessageLayouts
  // Whether the hook had layouts when the form opened. An edit that resets every
  // event must still send {}, or the stored ones stay.
  hadLayouts: boolean
}

const emptyForm: FormState = {
  url: '', secret: '', format: 'raw', all: false, events: [],
  categoryIds: [], priorities: [], groupIds: [], typeIds: [], itemIds: [], invert: false, hadFilter: false, layouts: {}, hadLayouts: false,
}

function fromHook(h: WebhookConfig): FormState {
  // An empty list is how a subscription from before events were required is
  // stored, and delivery treats it as "everything". Show it as that, so
  // saving it does not send the empty list the server now refuses.
  const all = h.events.length === 0 || h.events.includes('*')
  const filter = h.filter ?? NO_FILTER
  return {
    url: h.url ?? '',
    ...(h.url === undefined ? { urlMasked: h.url_masked ?? '' } : {}),
    secret: '',
    format: h.payload_format ?? 'raw',
    all,
    events: all ? h.events.filter(isOptIn) : h.events,
    categoryIds: filter.category_ids,
    priorities: filter.priorities,
    groupIds: filter.group_ids,
    typeIds: filter.type_ids ?? [],
    itemIds: filter.item_ids ?? [],
    invert: filter.invert,
    hadFilter: apiHasConditions(filter),
    layouts: h.message_layouts ?? {},
    hadLayouts: Object.keys(h.message_layouts ?? {}).length > 0,
  }
}

// ── Ticket filter (#413) ──────────────────────────────────────────────────────

const NO_FILTER: WebhookFilter = { category_ids: [], priorities: [], group_ids: [], invert: false }

// A filter has conditions when any list is non-empty. invert is not one.
const apiHasConditions = (f: WebhookFilter) =>
  f.category_ids.length + f.priorities.length + f.group_ids.length + (f.type_ids?.length ?? 0) + (f.item_ids?.length ?? 0) > 0
const hasConditions = (f: FormState) =>
  f.categoryIds.length + f.priorities.length + f.groupIds.length + f.typeIds.length + f.itemIds.length > 0

// The filter as the API takes it. invert goes only with a condition to invert:
// the server refuses an inverted empty filter, and with no conditions "send
// for" means every ticket.
function filterOf(f: FormState): WebhookFilter {
  return {
    category_ids: f.categoryIds,
    priorities: f.priorities,
    group_ids: f.groupIds,
    // Left out while empty, like the server leaves them out.
    ...(f.typeIds.length > 0 ? { type_ids: f.typeIds } : {}),
    ...(f.itemIds.length > 0 ? { item_ids: f.itemIds } : {}),
    invert: f.invert && hasConditions(f),
  }
}

// The list with value added (last, in the order ticked) or removed.
function withToggled<T extends string>(list: T[], value: T, on: boolean): T[] {
  const rest = list.filter((v) => v !== value)
  return on ? [...rest, value] : rest
}

// The chips the list shows for a hook's filter: "All tickets" for none,
// otherwise "All except" when inverted, then one chip per kind of condition,
// its values joined by "or". An id that names nothing reads as deleted.
function filterSummary(
  f: WebhookFilter | undefined,
  categories: Category[] | undefined,
  groups: Group[] | undefined,
): string[] {
  const filter = f ?? NO_FILTER
  if (!apiHasConditions(filter)) return ['All tickets']
  const chips: string[] = []
  if (filter.invert) chips.push('All except')
  if (filter.category_ids.length > 0) {
    chips.push(`Category: ${filter.category_ids.map((id) => nameOf(categories, id, 'Deleted category')).join(' or ')}`)
  }
  // Counts, not names: naming them would take a request per category and type
  // for every row.
  if (filter.type_ids?.length) chips.push(`Type: ${filter.type_ids.length} selected`)
  if (filter.item_ids?.length) chips.push(`Item: ${filter.item_ids.length} selected`)
  if (filter.priorities.length > 0) chips.push(`Priority: ${filter.priorities.join(' or ')}`)
  if (filter.group_ids.length > 0) {
    chips.push(`Group: ${filter.group_ids.map((id) => nameOf(groups, id, 'Deleted group')).join(' or ')}`)
  }
  return chips
}

// nameOf is the name of the category or group with id. While the list is still
// loading it shows a placeholder, not "deleted".
function nameOf(list: { id: string; name: string }[] | undefined, id: string, gone: string): string {
  if (list === undefined) return '…'
  return list.find((x) => x.id === id)?.name ?? gone
}

// How many events have a custom message layout (#697).
const customCount = (h: WebhookConfig) => Object.keys(h.message_layouts ?? {}).length

function eventsOf(f: FormState): string[] {
  const named = OPT_IN_EVENTS.filter((e) => f.events.includes(e))
  return f.all ? ['*', ...named] : [...EVENTS.filter((e) => f.events.includes(e)), ...named]
}

// The events a hook is told about, "All events" expanded: the ordinary events,
// plus the opt-in ones it names.
const subscribedOf = (f: FormState): string[] => (f.all ? [...EVENTS, ...f.events.filter(isOptIn)] : eventsOf(f))

const canSubmit = (f: FormState) => (f.urlMasked !== undefined || f.url.trim() !== '') && eventsOf(f).length > 0

// A blank secret means "none given" on create and "leave it alone" on edit —
// the API never sends the stored one back, so there is nothing to prefill and
// nothing to compare against. The filter is sent when there is one to send, or
// when an edit has cleared one; an unfiltered hook sends no filter key at all.
function toInput(f: FormState) {
  return {
    ...(f.urlMasked === undefined ? { url: f.url.trim() } : {}),
    payload_format: f.format,
    events: eventsOf(f),
    ...(f.secret !== '' ? { secret: f.secret } : {}),
    ...(hasConditions(f) || f.hadFilter ? { filter: filterOf(f) } : {}),
    // The whole map replaces the stored one. Sent when there is one to send, or
    // when an edit has reset the last; a hook with none sends no key at all.
    ...(Object.keys(f.layouts).length > 0 || f.hadLayouts ? { message_layouts: f.layouts } : {}),
  }
}

// The one refusal an operator is likely to hit: a hook pointed at something on
// their own network. Said plainly rather than as a generic failure.
function describe(err: unknown): string {
  const message = extractError(err)
  if (extractErrorCode(err) === 'invalid_url') {
    return `The URL was refused: ${message}. Webhook targets must be public http or https addresses; private, loopback and link-local addresses are blocked.`
  }
  if (extractErrorCode(err) === 'webhook_secret_unreadable') {
    return 'Its signing secret cannot be read. Choose Edit and enter a new one first.'
  }
  return message
}

// The server refuses a type outside the ticked categories and an item outside
// the ticked types (D37), so unticking a parent unticks what hangs under it.
// types and items are what the form has loaded; a child whose parent is not
// among them (not loaded yet) is kept.
function pruneUnder(form: FormState, types: TicketType[], items: TicketItem[]): FormState {
  const typeIds = form.typeIds.filter((tid) => {
    const t = types.find((x) => x.id === tid)
    return !t || form.categoryIds.length === 0 || form.categoryIds.includes(t.category_id)
  })
  const itemIds = form.itemIds.filter((iid) => {
    const it = items.find((x) => x.id === iid)
    return !it || typeIds.includes(it.type_id)
  })
  return { ...form, typeIds, itemIds }
}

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

function WebhookFields({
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

// ── Edit row ──────────────────────────────────────────────────────────────────

function EditRow({
  hook,
  onClose,
  categories,
  groups,
}: {
  hook: WebhookConfig
  onClose: () => void
  categories: Category[] | undefined
  groups: Group[] | undefined
}) {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(() => fromHook(hook))
  const [error, setError] = useState('')

  const save = useMutation({
    mutationFn: () => updateWebhook(hook.id, toInput(form)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'webhooks'] })
      onClose()
    },
    onError: (err) => setError(describe(err)),
  })

  return (
    <tr>
      <td colSpan={6} className="bg-subtle px-4 py-4">
        <form
          aria-label="Edit webhook"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (canSubmit(form)) save.mutate()
          }}
        >
          <WebhookFields
            form={form}
            onChange={(f) => {
              setForm(f)
              setError('')
            }}
            secretHint="At least 16 characters. Leave empty to keep the current secret. Typing here replaces it."
            categories={categories}
            groups={groups}
          />
          {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
          <div className="flex gap-2">
            <Button type="submit" size="sm" disabled={!canSubmit(form) || save.isPending}>
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
            <Button type="button" size="sm" variant="outline" onClick={onClose}>
              Cancel
            </Button>
          </div>
        </form>
      </td>
    </tr>
  )
}

// ── Delivery history ──────────────────────────────────────────────────────────

const DROP_LABEL: Record<string, string> = {
  disabled: 'hook switched off', unsubscribed: 'no longer subscribed to the event',
  url_changed: 'URL changed', filter: 'filter no longer admits the ticket',
  paused: "its API key, or that key's owner, is no longer active", unbuildable: 'body could not be built',
}

// What a delivery's outcome is called: "ok" or a failure class, nothing more.
// The server keeps no error text (#448).
function outcome(d: WebhookDeliveryRecord): string {
  if (d.result === 'ok') return `Delivered · ${d.status}`
  if (d.result === 'dropped') return `Dropped · ${DROP_LABEL[d.drop_reason ?? ''] ?? 'no longer wanted'}`
  const what = d.result === 'http_status' ? String(d.status) : (FAILURE_LABEL[d.result] ?? 'error')
  return d.retrying ? `Retrying · ${what}` : `Failed · ${what}`
}

function HistoryRow({ hook }: { hook: WebhookConfig }) {
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const query = useQuery({
    queryKey: ['admin', 'webhooks', hook.id, 'deliveries'],
    queryFn: () => listWebhookDeliveries(hook.id),
  })
  const { data: deliveries, isLoading } = query

  const redeliver = useMutation({
    mutationFn: (deliveryId: string) => redeliverWebhook(hook.id, deliveryId),
    onSuccess: () => {
      setError('')
      setNotice('Queued for redelivery. It appears here once it has been sent.')
    },
    onError: (err) => {
      setNotice('')
      setError(describe(err))
    },
  })

  return (
    <tr>
      <td colSpan={6} className="bg-subtle px-4 py-4">
        <section aria-label="Delivery history" className="space-y-2">
          <p className="text-xs text-fg-faint">
            The last 25 deliveries. Outcomes only: no payloads and no error text are kept.
            Redeliver sends the event again as a new delivery; a chat message is rebuilt from the ticket as it is now.
          </p>
          {notice && <p role="status" className="text-sm text-success-fg">{notice}</p>}
          {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
          <QueryError query={query} what="deliveries" />
          {isLoading ? (
            <Spinner />
          ) : query.isError && deliveries === undefined ? null : (deliveries ?? []).length === 0 ? (
            <p className="text-sm text-fg-faint">No deliveries yet.</p>
          ) : (
            <table className="w-full text-xs">
              <thead className="text-left uppercase text-fg-faint">
                <tr>
                  <th className="py-1 pr-3">Event</th>
                  <th className="py-1 pr-3">Result</th>
                  <th className="py-1 pr-3">Attempts</th>
                  <th className="py-1 pr-3">Last attempt</th>
                  <th className="py-1 text-right"><span className="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {(deliveries ?? []).map((d) => (
                  <tr key={d.id}>
                    <td className="py-1 pr-3 font-mono">{d.event}</td>
                    <td className="py-1 pr-3">{outcome(d)}</td>
                    <td className="py-1 pr-3">{d.attempts}</td>
                    <td className="py-1 pr-3">
                      <time dateTime={d.last_attempt_at}>{new Date(d.last_attempt_at).toLocaleString()}</time>
                    </td>
                    <td className="py-1 text-right">
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={redeliver.isPending}
                        onClick={() => redeliver.mutate(d.id)}
                      >
                        Redeliver
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      </td>
    </tr>
  )
}

// ── Page ──────────────────────────────────────────────────────────────────────

export function WebhooksPage() {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(emptyForm)
  const [createEnabled, setCreateEnabled] = useState(true)
  const [createError, setCreateError] = useState('')
  const [rowError, setRowError] = useState('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [historyId, setHistoryId] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<WebhookConfig | null>(null)
  const query = useQuery({
    queryKey: ['admin', 'webhooks'],
    queryFn: listWebhooks,
  })
  const { data: hooks = [], isLoading } = query
  const { data: categories } = useQuery({ queryKey: ['admin', 'categories'], queryFn: listCategories })
  const { data: groups } = useQuery({ queryKey: ['admin', 'groups'], queryFn: listGroups })

  const refresh = () => qc.invalidateQueries({ queryKey: ['admin', 'webhooks'] })

  const createMutation = useMutation({
    mutationFn: () => createWebhook({ ...toInput(form), url: form.url.trim(), ...(createEnabled ? {} : { enabled: false }) }),
    onSuccess: () => {
      // The form closes and resets. The secret is not left sitting in a field
      // after it has been sent, and nothing typed is kept for the next hook.
      setForm(emptyForm)
      setCreateEnabled(true)
      setCreateError('')
      create.done('Webhook created')
      refresh()
    },
    onError: (err) => setCreateError(describe(err)),
  })

  const create = useCreateDisclosure({
    addLabel: 'Add new webhook',
    discard: () => {
      setForm(emptyForm)
      setCreateEnabled(true)
      setCreateError('')
    },
    isDirty: () => JSON.stringify(form) !== JSON.stringify(emptyForm) || !createEnabled,
    busy: createMutation.isPending,
  })

  const toggleMutation = useMutation({
    mutationFn: (h: WebhookConfig) => updateWebhook(h.id, { enabled: !h.enabled }),
    onSuccess: () => {
      setRowError('')
      refresh()
    },
    onError: (err) => setRowError(describe(err)),
  })

  const reapproveMutation = useMutation({
    mutationFn: (id: string) => reapproveWebhook(id),
    onSuccess: () => {
      setRowError('')
      refresh()
    },
    onError: (err) => setRowError(describe(err)),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteWebhook(id),
    onSuccess: () => {
      setRowError('')
      refresh()
      setPendingDelete(null)
    },
    onError: (err) => {
      setPendingDelete(null)
      setRowError(describe(err))
    },
  })

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
          <h1 className="text-2xl font-bold text-fg">Webhooks</h1>
          <p className="mt-1 text-sm text-fg-faint">
            Send ticket events to another system as an HTTP POST. Targets must be public
            addresses. When a secret is set, each delivery is signed with it:{' '}
            <code className="font-mono text-xs">X-GHD-Signature-V2</code> covers{' '}
            <code className="font-mono text-xs">X-GHD-Timestamp</code>, <code className="font-mono text-xs">X-GHD-Delivery</code> and the body. The older{' '}
            <code className="font-mono text-xs">X-GHD-Signature</code> covers the body only and is deprecated. A secret is never
            shown again once saved. The list shows each hook&apos;s most recent delivery; History shows the last 25. Failed deliveries are retried for about an hour, so a receiver may see the same event more than once: use the <code className="font-mono text-xs">X-GHD-Delivery</code> header to spot a repeat.
            A hook can be limited to tickets in chosen categories, types, items, priorities or assigned groups. An event it filters out is not a delivery, so it gets no History entry. The filter is checked again at every retry and at Redeliver, so tightening it also stops what is still waiting to be sent.
          </p>
          </div>
          <Button id={create.triggerId} className="shrink-0 pointer-coarse:min-h-11" {...create.buttonProps}>
            {!create.open && <PlusIcon className="mr-2 h-4 w-4" />}
            {create.label}
          </Button>
        </div>

        <CreateStatus message={create.status} />

        {create.open && (
        <Card {...create.panelProps}>
          <CardHeader>
            <CardTitle className="text-sm">New webhook</CardTitle>
          </CardHeader>
          <CardContent>
            <form
              aria-label="New webhook"
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                if (canSubmit(form)) createMutation.mutate()
              }}
            >
              <WebhookFields
                form={form}
                onChange={(f) => {
                  setForm(f)
                  setCreateError('')
                }}
                secretHint="Optional. At least 16 characters. Used to sign deliveries; leave it empty to send deliveries unsigned. It cannot be read back afterwards."
                categories={categories}
                groups={groups}
              />
              <div className="space-y-1">
                <label className="flex min-h-[24px] items-center gap-2 text-sm text-fg">
                  <input
                    type="checkbox"
                    checked={createEnabled}
                    aria-describedby="new-webhook-enabled-hint"
                    onChange={(e) => {
                      setCreateEnabled(e.target.checked)
                      setCreateError('')
                    }}
                  />
                  <span>Enabled</span>
                </label>
                <p id="new-webhook-enabled-hint" className="text-xs text-fg-faint">
                  A disabled hook is saved but receives no deliveries until it is enabled.
                </p>
              </div>
              {createError && <p role="alert" className="text-sm text-danger-fg">{createError}</p>}
              <div className="flex gap-2">
                <Button type="submit" size="sm" className="pointer-coarse:min-h-11" disabled={!canSubmit(form) || createMutation.isPending}>
                  <PlusIcon className="mr-2 h-4 w-4" />
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="pointer-coarse:min-h-11"
                  onClick={create.requestCancel}
                  disabled={createMutation.isPending}
                >
                  Cancel
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
        )}

        {rowError && <p role="alert" className="text-sm text-danger-fg">{rowError}</p>}

        <QueryError query={query} what="webhooks" />

        {isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : query.isError && query.data === undefined ? null : (
          <div className="overflow-x-auto rounded-lg border bg-card">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs uppercase text-fg-faint">
                <tr>
                  <th className="px-4 py-3 text-left">URL and format</th>
                  <th className="px-4 py-3 text-left">Events</th>
                  <th className="px-4 py-3 text-left">Tickets</th>
                  <th className="px-4 py-3 text-left">Status</th>
                  <th className="px-4 py-3 text-left">Last delivery</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {hooks.map((h) =>
                  editingId === h.id ? (
                    <EditRow
                      key={h.id}
                      hook={h}
                      onClose={() => setEditingId(null)}
                      categories={categories}
                      groups={groups}
                    />
                  ) : (
                    <Fragment key={h.id}>
                    <tr>
                      <td className="min-w-[15rem] px-4 py-3">
                        <div className="font-mono text-xs text-fg break-all">{h.url ?? h.url_masked}</div>
                        <div className="mt-1 flex flex-wrap gap-x-1 text-xs text-fg-soft">
                          <span>{formatLabel(h.payload_format)}</span>
                          {isChatFormat(h.payload_format) && customCount(h) > 0 && (
                            <>
                              <span aria-hidden="true">·</span>
                              <span className="text-fg-faint">
                                {customCount(h)} custom layout{customCount(h) === 1 ? '' : 's'}
                              </span>
                            </>
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {h.events.length === 0 || h.events.includes('*') ? (
                            <>
                              <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-fg-soft">
                                All events
                              </span>
                              {h.events.filter(isOptIn).map((e) => (
                                <span
                                  key={e}
                                  className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft"
                                >
                                  {e}
                                </span>
                              ))}
                            </>
                          ) : (
                            h.events.map((e) => (
                              <span
                                key={e}
                                className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft"
                              >
                                {e}
                              </span>
                            ))
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {filterSummary(h.filter, categories, groups).map((chip) => (
                            <span key={chip} className="rounded bg-muted px-1.5 py-0.5 text-xs text-fg-soft wrap-anywhere">
                              {chip}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={
                            h.enabled
                              ? 'rounded bg-success-soft px-1.5 py-0.5 text-xs text-success-fg-strong'
                              : 'rounded bg-muted px-1.5 py-0.5 text-xs text-fg-muted'
                          }
                        >
                          {h.enabled ? 'Enabled' : 'Disabled'}
                        </span>
                        {h.paused && (
                          <div className="mt-1">
                            <span className="rounded bg-warning-soft px-1.5 py-0.5 text-xs font-medium text-warning-fg-strong">
                              Paused
                            </span>
                            <div className="mt-0.5 text-xs text-warning-fg">
                              {h.paused_reason ?? "Its API key, or that key's owner, is no longer active"}
                            </div>
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3"><LastDelivery d={h.last_delivery} /></td>
                      <td className="px-4 py-3 text-right">
                        <div className="ml-auto grid w-max grid-cols-2 gap-2">
                          {/* Re-approving cannot lift this pause; only a new secret can. */}
                          {h.secret_unreadable ? (
                            <Button size="sm" variant="outline" className="col-span-2" onClick={() => setEditingId(h.id)}>
                              Enter a new signing secret
                            </Button>
                          ) : h.paused && (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => reapproveMutation.mutate(h.id)}
                              disabled={reapproveMutation.isPending}
                            >
                              Re-approve
                            </Button>
                          )}
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() => toggleMutation.mutate(h)}
                            disabled={toggleMutation.isPending}
                          >
                            {h.enabled ? 'Disable' : 'Enable'}
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            aria-expanded={historyId === h.id}
                            onClick={() => setHistoryId(historyId === h.id ? null : h.id)}
                          >
                            History
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => setEditingId(h.id)}>
                            <PencilIcon className="mr-1 h-3.5 w-3.5" />
                            Edit
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
                            onClick={() => setPendingDelete(h)}
                          >
                            <Trash2Icon className="mr-1 h-3.5 w-3.5" />
                            Delete
                          </Button>
                        </div>
                      </td>
                    </tr>
                    {historyId === h.id && <HistoryRow hook={h} />}
                    </Fragment>
                  )
                )}
                {hooks.length === 0 && !query.isError && (
                  <tr>
                    <td colSpan={6} className="px-4 py-8 text-center text-fg-faint">
                      <p>
                        No webhooks yet. A webhook sends ticket events to another system as an HTTP POST.
                      </p>
                      {!create.open && (
                        <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                          <PlusIcon className="mr-2 h-4 w-4" />
                          Add new webhook
                        </Button>
                      )}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <ConfirmDialog {...create.discardProps} />

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) setPendingDelete(null) }}
        title="Delete this webhook?"
        description={
          <>
            Deliveries to <span className="break-all font-mono text-xs">{pendingDelete?.url ?? pendingDelete?.url_masked}</span>{' '}
            stop immediately. This cannot be undone.
          </>
        }
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
