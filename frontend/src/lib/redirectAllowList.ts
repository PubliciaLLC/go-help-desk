// The allow-list of places an app may return to (H6, setting
// mcp_connection_redirect_hosts). An entry is one of four forms, and the server
// (connection.ParseAllowList) is the judge of what it accepts; this says the
// same thing at once, and names the form, so that an administrator can see what
// an entry admits before saving.

export const MAX_ALLOW_LIST = 50

export type EntryKind = 'exact' | 'prefix' | 'host' | 'computer'

export type Classified = { ok: true; kind: EntryKind } | { ok: false; reason: string }

const NOT_A_PLACE =
  'That is not a place an app may return to. Use a full callback address (https://claude.ai/api/mcp/auth_callback), an address ending in / to allow everything under it, a host name (claude.ai), or localhost.'

const LOOPBACK = new Set(['localhost', '127.0.0.1', '[::1]'])

// A host the way the server reads one: letters, digits, dots and hyphens, in
// lower case, with no leading or trailing dot, no empty label and no leading
// hyphen. Non-ASCII hosts are written in punycode.
function validHost(h: string): boolean {
  if (h === '' || h.length > 253) return false
  if (h.startsWith('.') || h.endsWith('.') || h.includes('..') || h.startsWith('-')) return false
  return /^[a-z0-9.-]+$/.test(h)
}

export function classifyEntry(raw: string): Classified {
  const e = raw.trim()
  if (e === '') return { ok: false, reason: 'Type something to add: the list is empty otherwise.' }
  // Printable ASCII only, no fragment, no backslash: what the server refuses first.
  if (!/^[\x21-\x7e]+$/.test(e) || /[#\\]/.test(e)) return { ok: false, reason: NOT_A_PLACE }

  if (e.includes('://')) {
    let u: URL
    try {
      u = new URL(e)
    } catch {
      return { ok: false, reason: NOT_A_PLACE }
    }
    if (u.username !== '' || u.password !== '' || u.host === '') return { ok: false, reason: NOT_A_PLACE }
    const kind: EntryKind = e.endsWith('/') ? 'prefix' : 'exact'
    if (u.protocol === 'https:') return { ok: true, kind }
    if (u.protocol === 'http:' && LOOPBACK.has(u.hostname)) return { ok: true, kind }
    return { ok: false, reason: 'Only https addresses are allowed (http only for localhost, 127.0.0.1 and [::1]).' }
  }

  if (e.toLowerCase() === 'localhost') return { ok: true, kind: 'computer' }
  if (e.includes(':')) {
    return {
      ok: false,
      reason: 'Write the host without a port: a host admits every port. To name a port, give the full callback address.',
    }
  }
  if (!validHost(e.toLowerCase())) return { ok: false, reason: NOT_A_PLACE }
  return { ok: true, kind: 'host' }
}

/** What each form admits, in the words the list shows beside an entry. */
export const KIND_WORDS: Record<EntryKind, string> = {
  exact: 'This address only',
  prefix: 'Everything under this address',
  host: 'Every page on this host, on any port',
  computer: 'Apps on this computer',
}

export type Added = { ok: true; list: string[] } | { ok: false; reason: string }

/**
 * The list with one more entry, or why not. A bare host is lower-cased (the
 * server compares it so); an address keeps its case, because its path may
 * depend on it.
 */
export function addEntry(list: readonly string[], raw: string): Added {
  const c = classifyEntry(raw)
  if (!c.ok) return c
  const trimmed = raw.trim()
  const entry = c.kind === 'host' || c.kind === 'computer' ? trimmed.toLowerCase() : trimmed
  if (list.length >= MAX_ALLOW_LIST) {
    return { ok: false, reason: `The list holds at most ${MAX_ALLOW_LIST} entries.` }
  }
  const same = (a: string) => (c.kind === 'host' || c.kind === 'computer' ? a.toLowerCase() === entry : a === entry)
  if (list.some(same)) return { ok: false, reason: 'That entry is already in the list.' }
  return { ok: true, list: [...list, entry] }
}

/** What DESIGN suggests: the callbacks of the assistants people most often connect, and this computer. */
export const SUGGESTED_ENTRIES: { label: string; entry: string }[] = [
  { label: 'Claude (claude.ai)', entry: 'https://claude.ai/api/mcp/auth_callback' },
  { label: 'Claude (claude.com)', entry: 'https://claude.com/api/mcp/auth_callback' },
  { label: 'ChatGPT', entry: 'https://chatgpt.com/connector_platform_oauth_redirect' },
  { label: 'Apps on this computer', entry: 'localhost' },
]
