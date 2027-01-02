const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export interface AuditSearch {
  credential_id?: string
}

// The address of the Audit Log. "What this key did" and "What this client did"
// link to it with ?credential_id=<the row's id>. Anything that is not a UUID is
// dropped rather than sent to be refused: the server answers 400 to it, and a
// stale or hand-edited link should open the log, not an error.
export function parseAuditSearch(search: Record<string, unknown>): AuditSearch {
  const id = search.credential_id
  return typeof id === 'string' && UUID.test(id) ? { credential_id: id } : {}
}
