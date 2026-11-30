import type { AuditVia } from '@/api/types'

// The doors' names, as the chips and the Audit Log's Door filter say them: one
// vocabulary. Only the doors that are not the ordinary case get a chip of their
// own (AuditProvenance); the filter offers all six.
export const DOOR_LABELS: Record<AuditVia, string> = {
  web: 'via web',
  api: 'via API',
  mcp: 'via MCP',
  guest: 'via guest',
  system: 'via system',
  cli: 'via CLI',
}
