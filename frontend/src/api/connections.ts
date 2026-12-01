import { api } from './client'
import { seg } from './seg'
import type {
  AdminConnectionView,
  ConnectApproveInput,
  ConnectionView,
  ConnectRedirect,
  ConnectRequestAnswer,
  RevokedCount,
} from './types'

// The consent page's three calls (H6). The handle is a one-time secret that
// names a pending request, so it travels in the body and never in a path: a
// path lands in the request log (src/api/pathSegments.test.ts checks that no
// path here is built from a variable at all).

/** What the request is: an error to carry back to the app, or the details to ask about. Needs a session for the latter. */
export async function requestConsent(handle: string): Promise<ConnectRequestAnswer> {
  const res = await api.post<ConnectRequestAnswer>('/connect/request', { handle })
  return res.data
}

/** Allow it. Answers with the app's callback address, code included. */
export async function approveConsent(input: ConnectApproveInput): Promise<ConnectRedirect> {
  const res = await api.post<ConnectRedirect>('/connect/approve', input)
  return res.data
}

/** Cancel it. Answers with the app's callback address carrying `access_denied`. No session needed. */
export async function denyConsent(handle: string): Promise<ConnectRedirect> {
  const res = await api.post<ConnectRedirect>('/connect/deny', { handle })
  return res.data
}

// ── The person's own connections, and the administrator's view ───────────────

// The shape of a row id. The server answers a malformed ?client= with a 400,
// but it answers an EMPTY one as "no app", and for DELETE /admin/connections
// "no app" is every connection there is. A page that hands over an id it does
// not have yet (a row still loading, a field a server left out) must therefore
// stop here, before a request exists, not rely on the server to notice.
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function rowId(what: string, v: unknown): string {
  if (typeof v !== 'string' || !UUID.test(v)) {
    throw new Error(`${what} must be an id; refusing to send a request that names none`)
  }
  return v
}

/** The caller's own connections, newest first. Listed whether or not connecting is switched on. */
export async function listMyConnections(): Promise<ConnectionView[]> {
  const res = await api.get<ConnectionView[]>('/me/connections')
  return res.data
}

/** End one of the caller's own. Somebody else's is a 404. */
export async function disconnectMyConnection(id: string): Promise<void> {
  const grant = rowId('the connection', id)
  await api.delete(`/me/connections/${seg(grant)}`)
}

/** End every one of the caller's own. */
export async function disconnectMyConnections(): Promise<RevokedCount> {
  const res = await api.delete<RevokedCount>('/me/connections')
  return res.data
}

/** One person's connections, for an administrator. */
export async function listUserConnections(userId: string): Promise<AdminConnectionView[]> {
  const res = await api.get<AdminConnectionView[]>(`/admin/users/${seg(userId)}/connections`)
  return res.data
}

/** Step-up. End one connection of one person. */
export async function disconnectUserConnection(userId: string, grantId: string): Promise<void> {
  const person = rowId('the person', userId)
  const grant = rowId('the connection', grantId)
  await api.delete(`/admin/users/${seg(person)}/connections/${seg(grant)}`)
}

/** Step-up. End every connection of one person. */
export async function disconnectUserConnections(userId: string): Promise<RevokedCount> {
  const person = rowId('the person', userId)
  const res = await api.delete<RevokedCount>(`/admin/users/${seg(person)}/connections`)
  return res.data
}

export interface AllConnectionsPage {
  items: AdminConnectionView[]
  /** From X-Total-Count: every match, not just this page. */
  total: number
}

/** The organisation-wide list, one page of it. `client` narrows it to one app and must be a real id when given. */
export async function listAllConnections(q: { client?: string; limit?: number; offset?: number }): Promise<AllConnectionsPage> {
  const params: { client?: string; limit?: number; offset?: number } = {}
  if (q.client !== undefined) params.client = rowId('the app', q.client)
  if (q.limit !== undefined) params.limit = q.limit
  if (q.offset !== undefined) params.offset = q.offset
  const res = await api.get<AdminConnectionView[]>('/admin/connections', { params })
  const total = Number(res.headers?.['x-total-count'])
  return { items: res.data, total: Number.isFinite(total) ? total : res.data.length }
}

/**
 * Step-up. "Disconnect everyone from this app": every person's connections to
 * one app. The id is checked HERE, before anything is sent, and there is no
 * way to call this without one: the server reads a missing or empty ?client=
 * as every app, which is what disconnectAllConnections is for and what this
 * must never turn into.
 */
export async function disconnectAppEverywhere(appId: string): Promise<RevokedCount> {
  const client = rowId('the app', appId)
  const res = await api.delete<RevokedCount>('/admin/connections', { params: { client } })
  return res.data
}

/** Step-up. Every connection there is, of every app and person. The switch-off dialog's "Yes". */
export async function disconnectAllConnections(): Promise<RevokedCount> {
  const res = await api.delete<RevokedCount>('/admin/connections')
  return res.data
}
