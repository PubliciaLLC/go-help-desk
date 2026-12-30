import { type ChatFormat } from './WebhookLayoutFields'
import type { WebhookConfig, WebhookPayloadFormat, WebhookFilter, WebhookMessageLayouts, Priority, TicketType, TicketItem } from '@/api/types'

// What the server accepts (notify.WebhookEvents, the OpenAPI WebhookEvent enum):
// the ordinary events, which "All events" covers. The two opt-in events are
// listed apart, below. "*" is sent for "all events"; the server refuses an
// empty list. The SLA events (#670) are ordinary, so they sit here.
export const EVENTS = [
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
export const OPT_IN_EVENTS = ['ticket.followed', 'ticket.unfollowed'] as const
export const isOptIn = (e: string) => (OPT_IN_EVENTS as readonly string[]).includes(e)

// notify.Formats, in the same order. The values are what the API stores; the
// labels are what an operator recognises.
export const FORMATS: { value: WebhookPayloadFormat; label: string }[] = [
  { value: 'raw', label: 'Raw JSON' },
  { value: 'slack', label: 'Slack' },
  { value: 'teams', label: 'Microsoft Teams' },
  { value: 'discord', label: 'Discord' },
  { value: 'jira', label: 'Jira Automation' },
]

// The formats a message layout (#697) applies to.
export const isChatFormat = (f: WebhookPayloadFormat): f is ChatFormat => f === 'slack' || f === 'teams' || f === 'discord'

// The priorities a filter can name, in the order the other lists show them.
export const PRIORITIES: Priority[] = ['critical', 'high', 'medium', 'low']

// ── Form state ────────────────────────────────────────────────────────────────

// "All events" is its own flag rather than a "*" entry in the set, so there is
// no state in which "*" and an ordinary event are both selected. The opt-in
// events are the exception: they are listed by name beside "*", because "*"
// does not cover them. With "All events" ticked, events holds only those.
export interface FormState {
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

export const emptyForm: FormState = {
  url: '', secret: '', format: 'raw', all: false, events: [],
  categoryIds: [], priorities: [], groupIds: [], typeIds: [], itemIds: [], invert: false, hadFilter: false, layouts: {}, hadLayouts: false,
}

export function fromHook(h: WebhookConfig): FormState {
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

export const NO_FILTER: WebhookFilter = { category_ids: [], priorities: [], group_ids: [], invert: false }

// A filter has conditions when any list is non-empty. invert is not one.
export const apiHasConditions = (f: WebhookFilter) =>
  f.category_ids.length + f.priorities.length + f.group_ids.length + (f.type_ids?.length ?? 0) + (f.item_ids?.length ?? 0) > 0
export const hasConditions = (f: FormState) =>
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
export function withToggled<T extends string>(list: T[], value: T, on: boolean): T[] {
  const rest = list.filter((v) => v !== value)
  return on ? [...rest, value] : rest
}

function eventsOf(f: FormState): string[] {
  const named = OPT_IN_EVENTS.filter((e) => f.events.includes(e))
  return f.all ? ['*', ...named] : [...EVENTS.filter((e) => f.events.includes(e)), ...named]
}

// The events a hook is told about, "All events" expanded: the ordinary events,
// plus the opt-in ones it names.
export const subscribedOf = (f: FormState): string[] => (f.all ? [...EVENTS, ...f.events.filter(isOptIn)] : eventsOf(f))

export const canSubmit = (f: FormState) => (f.urlMasked !== undefined || f.url.trim() !== '') && eventsOf(f).length > 0

// A blank secret means "none given" on create and "leave it alone" on edit —
// the API never sends the stored one back, so there is nothing to prefill and
// nothing to compare against. The filter is sent when there is one to send, or
// when an edit has cleared one; an unfiltered hook sends no filter key at all.
export function toInput(f: FormState) {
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

// The server refuses a type outside the ticked categories and an item outside
// the ticked types (D37), so unticking a parent unticks what hangs under it.
// types and items are what the form has loaded; a child whose parent is not
// among them (not loaded yet) is kept.
export function pruneUnder(form: FormState, types: TicketType[], items: TicketItem[]): FormState {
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
