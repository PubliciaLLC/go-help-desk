import { api } from './client'
import { seg } from './seg'
import axios from 'axios'
import type { TicketListParams } from '@/lib/ticketSearch'
import type { Ticket, Reply, TicketLink, LinkType, Tag, Attachment, Category, TicketType, TicketItem, StatusHistoryEntry, TicketAuditEntry, TicketFollower, Assignment, TicketFieldValue, CannedResponse, Priority, CopyList, CopyRecipient, CreateWarning } from './types'

export interface CreateTicketInput {
  subject: string
  description: string
  category_id: string
  type_id?: string
  item_id?: string
  priority?: string
  guest_email?: string
  guest_name?: string
  guest_phone?: string
  custom_fields?: Record<string, string>
  // Staff and administrators only (#444): who the ticket is for when it is not
  // the caller. At most one; the server refuses both, and refuses either from
  // a requester.
  reporter_user_id?: string
  reporter_email?: string
  // The one channel a person picks (#130): staff who took a call and are
  // filing for the caller. Sent only with one of the two fields above, from the
  // web form; the server refuses it from an API key and without a requester.
  source_channel?: 'phone'
  // Copy recipients (WP-23): addresses, in the order the chips show them. The
  // server refuses the whole ticket if one is refused, and says which with
  // `field: "cc[n]"` (see ccFieldIndex).
  cc?: string[]
}

// The chip a create answer names, from `error.field: "cc[n]"`, or undefined when
// the answer names no copy address. Anything else is left to extractError.
export function ccFieldIndex(err: unknown): number | undefined {
  const field = (err as { response?: { data?: { error?: { field?: unknown } } } })
    ?.response?.data?.error?.field
  const m = typeof field === 'string' ? /^cc\[(\d+)\]$/.exec(field) : null
  return m ? Number(m[1]) : undefined
}

// A person the requester picker offers: all it draws, and no more.
export interface RequesterHit {
  id: string
  display_name: string
  email: string
}

// Accounts to file a ticket for, found by name or address. Staff and
// administrators only; the server answers 400 under two characters and returns
// at most ten.
export async function lookupRequesters(q: string): Promise<RequesterHit[]> {
  const res = await api.get<RequesterHit[]>('/users/lookup', { params: { q } })
  return res.data ?? []
}

// One account by id: what the requester chip does with the id in the address
// after a reload. Null for a 404, which the server gives alike to an id that
// names nobody and to a disabled, deleted or service account, so the page
// cannot tell those apart and does not try.
export async function lookupRequesterById(id: string): Promise<RequesterHit | null> {
  try {
    const res = await api.get<RequesterHit>('/users/lookup', { params: { id } })
    return res.data
  } catch (err) {
    if (axios.isAxiosError(err) && err.response?.status === 404) return null
    throw err
  }
}

// 'visible' is every ticket the caller can see, for staff/admin search (#444).
// 'assigned_to_me' and 'my_groups' are the two halves of 'mine' (#676).
export type TicketScope = 'mine' | 'assigned_to_me' | 'my_groups' | 'unassigned' | 'all' | 'visible'

export async function listTickets(params?: {
  assignee_group_id?: string
  q?: string
  scope?: TicketScope
  reporter_id?: string
  limit?: number
  offset?: number
}): Promise<Ticket[]> {
  const res = await api.get<Ticket[]>('/tickets', { params })
  return res.data ?? []
}

export interface TicketSearchResult {
  tickets: Ticket[]
  // The server's verdict on whether the replies were fully searched, or
  // undefined when it gave none. Undefined is unknown, not false: the header
  // comes only with a reply search, and only when the server has something to
  // say, so a missing one must not be read as either answer.
  repliesSearched?: boolean
  // 'building' while the reply index is still being built after an upgrade;
  // undefined when the server did not say, which is not the same as ready.
  replyIndex?: 'building'
}

// The ticket list page's request. Separate from listTickets, which the linked
// tickets panel uses and which keeps sending arrays the way axios does by
// default: here a repeated filter is a repeated key (status_id=a&status_id=b),
// which is what the API reads.
//
// The body stays a bare array. What the server could not do for the replies
// travels in two response headers (X-Replies-Searched, X-Reply-Index), read
// here and nowhere else.
export async function searchTickets(params: TicketListParams): Promise<TicketSearchResult> {
  const res = await api.get<Ticket[] | null>('/tickets', { params, paramsSerializer: { indexes: null } })
  const searched = res.headers?.['x-replies-searched']
  return {
    tickets: res.data ?? [],
    repliesSearched: searched === 'true' ? true : searched === 'false' ? false : undefined,
    replyIndex: res.headers?.['x-reply-index'] === 'building' ? 'building' : undefined,
  }
}

// The Idempotency-Key header (docs/DESIGN.md, Idempotency-Key). With no key
// there is no third argument at all: the request is what it always was.
function keyed(key?: string) {
  return key ? [{ headers: { 'Idempotency-Key': key } }] as const : ([] as const)
}

export async function createTicket(input: CreateTicketInput, idempotencyKey?: string): Promise<Ticket & { warnings?: CreateWarning[] }> {
  // The description comes from the Markdown editor (or its textarea fallback),
  // so it is Markdown. A REST client that says nothing gets plain; this one says.
  const res = await api.post<Ticket & { warnings?: CreateWarning[] }>('/tickets', { ...input, format: 'markdown' }, ...keyed(idempotencyKey))
  return res.data
}

export async function getTicket(id: string): Promise<Ticket> {
  const res = await api.get<Ticket>(`/tickets/${seg(id)}`)
  return res.data
}

export async function updateTicket(
  id: string,
  patch: {
    status_id?: string
    assignee_user_id?: string
    assignee_group_id?: string
    // Unassigns the ticket. Needed because the two fields above cannot express
    // "nobody": an explicit null and an omitted key are indistinguishable to
    // the server, which decodes both into a nil *uuid.UUID.
    clear_assignee?: boolean
    category_id?: string
    type_id?: string | null
    item_id?: string | null
    // Staff and admin only; refused (409 ticket_closed) on a Resolved or
    // Closed ticket. The server re-matches the SLA policy (#443).
    priority?: Priority
  }
): Promise<Ticket> {
  const res = await api.patch<Ticket>(`/tickets/${seg(id)}`, patch)
  return res.data
}

// Who a ticket is for, after a change (#857): an account, or a guest address
// with the name the guest is known by. The same field names as create. Nobody is
// mailed unless notify_new_requester is true (#1124).
export type RequesterChange = (
  | { reporter_user_id: string }
  | { reporter_email: string; guest_name: string; guest_phone?: string }
) & { notify_new_requester?: boolean }
| { reporter_user_id: string }
  | { reporter_email: string; guest_name: string; guest_phone?: string }

// PUT /tickets/{id}/requester. Staff and administrators only; the server
// answers the ticket as the caller may read it. The new requester is mailed only
// when notify_new_requester is true.
export async function changeRequester(id: string, body: RequesterChange): Promise<Ticket> {
  const res = await api.put<Ticket>(`/tickets/${seg(id)}/requester`, body)
  return res.data
}

export async function resolveTicket(id: string, notes?: string): Promise<Ticket> {
  const res = await api.post<Ticket>(`/tickets/${seg(id)}/resolve`, { notes })
  return res.data
}

// Force-reopens a Closed ticket. Refused (409) unless the instance's
// closed_reopen_policy lets the caller's role; the ticket response's
// can_reopen says whether to offer it.
export async function reopenTicket(id: string): Promise<Ticket> {
  const res = await api.post<Ticket>(`/tickets/${seg(id)}/reopen`, {})
  return res.data
}

// The way forward from a Closed ticket (#349): a new ticket, linked to it,
// that starts open. Available whether or not the instance lets anyone reopen a
// closed ticket (closed_reopen_policy, off by default).
export async function createFollowUp(id: string): Promise<Ticket> {
  const res = await api.post<Ticket>(`/tickets/${seg(id)}/follow-up`, {})
  return res.data
}

export async function closeTicket(id: string): Promise<Ticket> {
  const res = await api.post<Ticket>(`/tickets/${seg(id)}/close`, {})
  return res.data
}

export async function listReplies(ticketId: string): Promise<Reply[]> {
  const res = await api.get<Reply[]>(`/tickets/${seg(ticketId)}/replies`)
  return res.data
}

export async function listStatusHistory(ticketId: string): Promise<StatusHistoryEntry[]> {
  const res = await api.get<StatusHistoryEntry[]>(`/tickets/${seg(ticketId)}/history`)
  return res.data
}

export async function listTicketFollowers(ticketId: string): Promise<TicketFollower[]> {
  const res = await api.get<TicketFollower[]>(`/tickets/${seg(ticketId)}/followers`)
  return res.data ?? []
}

// Both are idempotent and answer 204 (#441).
export async function followTicket(ticketId: string): Promise<void> {
  await api.put(`/tickets/${seg(ticketId)}/follow`)
}

// #695: add or remove somebody else. A 422 on the add says why they cannot
// follow (follower_not_eligible, follower_cannot_view_ticket).
export async function addTicketFollower(ticketId: string, userId: string): Promise<void> {
  await api.put(`/tickets/${seg(ticketId)}/followers/${seg(userId)}`)
}

export async function removeTicketFollower(ticketId: string, userId: string): Promise<void> {
  await api.delete(`/tickets/${seg(ticketId)}/followers/${seg(userId)}`)
}

export async function unfollowTicket(ticketId: string): Promise<void> {
  await api.delete(`/tickets/${seg(ticketId)}/follow`)
}

// Copy recipients on a ticket (WP-22). The list is answered in the viewer's own
// shape. The add is session only; `canReply` is sent only by staff, who alone may
// choose it, and is left out of a requester's add (the server refuses it there).
export async function listTicketCCs(ticketId: string): Promise<CopyRecipient[]> {
  const res = await api.get<CopyList>(`/tickets/${seg(ticketId)}/ccs`)
  return res.data.ccs ?? []
}

export async function addTicketCCs(
  ticketId: string,
  emails: string[],
  canReply?: boolean,
): Promise<CopyRecipient[]> {
  const body: { emails: string[]; can_reply?: boolean } = { emails }
  if (canReply !== undefined) body.can_reply = canReply
  const res = await api.post<CopyList>(`/tickets/${seg(ticketId)}/ccs`, body)
  return res.data.ccs ?? []
}

// Removes one copy row. A copy removes its own row ("Remove me"); a requester the
// rows it added; staff any row in reach.
export async function removeTicketCC(ticketId: string, ccId: string): Promise<void> {
  await api.delete(`/tickets/${seg(ticketId)}/ccs/${seg(ccId)}`)
}

export async function listTicketAudit(ticketId: string): Promise<TicketAuditEntry[]> {
  const res = await api.get<TicketAuditEntry[]>(`/tickets/${seg(ticketId)}/audit`)
  return res.data
}

export async function addReply(
  ticketId: string,
  body: string,
  internal = false,
  notifyCustomer = true,
  idempotencyKey?: string
): Promise<Reply> {
  const res = await api.post<Reply>(`/tickets/${seg(ticketId)}/replies`, {
    body,
    internal,
    notify_customer: notifyCustomer,
    // Written in the Markdown editor; see createTicket.
    format: 'markdown',
  }, ...keyed(idempotencyKey))
  return res.data
}

export async function listLinks(ticketId: string): Promise<TicketLink[]> {
  const res = await api.get<TicketLink[]>(`/tickets/${seg(ticketId)}/links`)
  return res.data
}

export async function addLink(
  ticketId: string,
  targetId: string,
  linkType: LinkType
): Promise<void> {
  await api.post(`/tickets/${seg(ticketId)}/links`, { target_id: targetId, link_type: linkType })
}

export async function removeLink(
  ticketId: string,
  targetId: string,
  linkType: LinkType
): Promise<void> {
  await api.delete(`/tickets/${seg(ticketId)}/links/${seg(targetId)}/${seg(linkType)}`)
}

export function duplicateResolutionNotes(targetTrackingNumber: string): string {
  return `Duplicate of ${targetTrackingNumber}`
}

export async function addDuplicateLinkAndResolve(
  ticketId: string,
  targetId: string,
  resolutionNotes: string
): Promise<Ticket> {
  const res = await api.post<Ticket>(`/tickets/${seg(ticketId)}/links`, {
    target_id: targetId,
    link_type: 'duplicate_of',
    resolve_as_duplicate: true,
    resolution_notes: resolutionNotes,
  })
  return res.data
}

// ── Tags ──────────────────────────────────────────────────────────────────────

export async function searchTags(q: string): Promise<Tag[]> {
  const res = await api.get<Tag[]>('/tags', { params: { q } })
  return res.data
}

export async function listTicketTags(ticketId: string): Promise<Tag[]> {
  const res = await api.get<Tag[]>(`/tickets/${seg(ticketId)}/tags`)
  return res.data
}

export async function addTicketTag(ticketId: string, name: string): Promise<Tag> {
  const res = await api.post<Tag>(`/tickets/${seg(ticketId)}/tags`, { name })
  return res.data
}

export async function removeTicketTag(ticketId: string, tagId: string): Promise<void> {
  await api.delete(`/tickets/${seg(ticketId)}/tags/${seg(tagId)}`)
}

// ── Public categories/types (no admin auth, active only) ──────────────────────

export async function listPublicCategories(): Promise<Category[]> {
  const res = await api.get<Category[]>('/categories')
  return res.data
}

export async function listPublicTypes(categoryId: string): Promise<TicketType[]> {
  const res = await api.get<TicketType[]>(`/categories/${seg(categoryId)}/types`)
  return res.data
}

export async function listPublicItems(categoryId: string, typeId: string): Promise<TicketItem[]> {
  const res = await api.get<TicketItem[]>(`/categories/${seg(categoryId)}/types/${seg(typeId)}/items`)
  return res.data
}

// ── Attachments ───────────────────────────────────────────────────────────────

export async function listAttachments(ticketId: string): Promise<Attachment[]> {
  const res = await api.get<Attachment[]>(`/tickets/${seg(ticketId)}/attachments`)
  return res.data
}

export async function uploadAttachment(ticketId: string, file: File): Promise<Attachment> {
  const form = new FormData()
  form.append('file', file)
  const res = await api.post<Attachment>(`/tickets/${seg(ticketId)}/attachments`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  })
  return res.data
}

/**
 * Asks the configured reputation service about this attachment again.
 *
 * Returns the attachment with its refreshed verdict. Refused with 409 on a
 * detection (engines do not un-flag a file), 429 when the same hash was
 * checked inside the last seven days, and 503 when there is no lookup
 * configured or the day's allowance is spent — each carrying a message that
 * says which.
 */
// `provider` re-checks one service rather than every enabled one. The expanded
// attachment row gives each service its own control, because each verdict has
// its own expiry clock; omitting it keeps the original behaviour, which the
// row's own merged control still wants.
export async function recheckAttachmentReputation(
  ticketId: string,
  attachmentId: string,
  provider?: string
): Promise<Attachment> {
  const path = `/tickets/${seg(ticketId)}/attachments/${seg(attachmentId)}/reputation`
  const res = await api.post<Attachment>(
    provider ? `${path}?provider=${encodeURIComponent(provider)}` : path,
    {}
  )
  return res.data
}

export function attachmentDownloadUrl(ticketId: string, attachmentId: string): string {
  return `/api/v1/tickets/${seg(ticketId)}/attachments/${seg(attachmentId)}`
}

// ── Custom fields ─────────────────────────────────────────────────────────────

export async function resolveFieldsForCTI(params: {
  category_id: string
  type_id?: string
  item_id?: string
}): Promise<Assignment[]> {
  const res = await api.get<Assignment[]>('/tickets/fields', { params })
  return res.data
}

export async function listTicketCustomFields(ticketId: string): Promise<TicketFieldValue[]> {
  const res = await api.get<TicketFieldValue[]>(`/tickets/${seg(ticketId)}/custom-fields`)
  return res.data
}

export async function putTicketCustomFields(
  ticketId: string,
  values: Record<string, string>
): Promise<void> {
  await api.put(`/tickets/${seg(ticketId)}/custom-fields`, values)
}

// ── Canned responses ──────────────────────────────────────────────────────────

export async function listTicketCannedResponses(ticketId: string): Promise<CannedResponse[]> {
  const res = await api.get<CannedResponse[]>(`/tickets/${seg(ticketId)}/canned-responses`)
  return res.data
}
