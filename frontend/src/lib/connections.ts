import { fmtAgo } from '@/lib/format'
import type { AdminConnectionView, ConnectionView } from '@/api/types'

// The words the connected-apps screens share (H6): what a connection may do,
// where its app returns to, and when it was last used. All of it is derived from
// the server's fields; none of the app's own text is ever more than text.

/** The query key every reader of the organisation-wide connections shares, so one invalidation refreshes them all. */
export const ORG_CONNECTIONS_KEY = ['admin', 'connections']

/** "Read and write" when write is among the scopes, else "Read only". */
export function accessWords(scopes: readonly string[]): string {
  return scopes.includes('tickets:write') ? 'Read and write' : 'Read only'
}

/** Where the app returns to: its host, or "an app on this computer" for a loopback one (whose address is no use to anyone). */
export function returnsWords(r: ConnectionView['redirect']): string {
  return r.kind === 'loopback' ? 'an app on this computer' : r.host
}

/** "never", or how long ago. */
export function lastUsedWords(iso: string | null, now: Date = new Date()): string {
  return iso === null ? 'never' : fmtAgo(iso, now)
}

/** One app, with the connections people hold to it. */
export interface AppGroup {
  /** The app's row id; null when the server did not send one, and nothing may be done to the app by id then. */
  appId: string | null
  name: string
  /** Where it returns to, from its first connection. */
  redirect: ConnectionView['redirect']
  rows: AdminConnectionView[]
  /** The most recent use of any of its connections, or null when none was used. */
  lastUsed: string | null
}

/**
 * The organisation-wide list, grouped by app, in the order apps first appear. A
 * row without an app id is a group by itself with no id: grouping two unknown
 * apps together would let "everyone from this app" name more than one.
 */
export function groupByApp(rows: readonly AdminConnectionView[]): AppGroup[] {
  const groups = new Map<string, AppGroup>()
  for (const r of rows) {
    const known = typeof r.app_id === 'string' && r.app_id !== ''
    const key = known ? `app:${r.app_id}` : `row:${r.id}`
    let g = groups.get(key)
    if (!g) {
      g = { appId: known ? r.app_id : null, name: r.client_name, redirect: r.redirect, rows: [], lastUsed: null }
      groups.set(key, g)
    }
    g.rows.push(r)
    if (r.last_used_at !== null && (g.lastUsed === null || Date.parse(r.last_used_at) > Date.parse(g.lastUsed))) g.lastUsed = r.last_used_at
  }
  return [...groups.values()]
}
