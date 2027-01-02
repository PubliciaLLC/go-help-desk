// Says which group or category, type or item an audit entry is about. Archiving,
// restoring and deleting one of these (1.3.0) writes an entry whose AuditDiff shows
// only "active" (an archive) or nothing (a delete, which has no "after"), so without
// this line the row would not name the group or the node it is about.
//
// group_name and cti_path are text an administrator wrote. The server allow-lists
// them (audit.shownKeys) and they are shown as text, never as markup.

function text(side: Record<string, unknown> | null | undefined, key: string): string {
  const v = side?.[key]
  return typeof v === 'string' ? v : ''
}

const CATALOGUE_TYPES = new Set(['group', 'category', 'type', 'item'])

export function CatalogueAuditContext({
  entityType,
  before,
  after,
}: {
  entityType: string
  before?: Record<string, unknown> | null
  after?: Record<string, unknown> | null
}) {
  if (!CATALOGUE_TYPES.has(entityType)) return null
  // After is the newer side; a delete has only before.
  const key = entityType === 'group' ? 'group_name' : 'cti_path'
  const line = text(after, key) || text(before, key)
  if (!line) return null
  return <p className="mt-0.5 text-fg-muted wrap-anywhere">{line}</p>
}
