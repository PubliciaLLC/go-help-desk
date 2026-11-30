import { Link } from '@tanstack/react-router'
import type { AuditCredentialKind, AuditVia } from '@/api/types'
import { DOOR_LABELS } from '@/lib/auditDoors'

// Which door an audit entry came through and what opened it (migration 000075):
// "via MCP", "via API key", "via OAuth client", "via assistant". Shared by the
// ticket's activity feed and the admin Audit Log.
//
// A person's session is the ordinary case and says nothing. "api" is left out
// because the credential chip already says it (an API key or an OAuth client is
// what "api" means), and an entry with no provenance says nothing at all.

const DOORS: Partial<Record<AuditVia, string>> = {
  mcp: DOOR_LABELS.mcp,
  guest: DOOR_LABELS.guest,
  system: DOOR_LABELS.system,
  cli: DOOR_LABELS.cli,
}

const CREDENTIALS: Record<AuditCredentialKind, string> = {
  api_key: 'via API key',
  oauth_client: 'via OAuth client',
  oauth_token: 'via assistant',
}

const chip = 'rounded bg-muted px-1.5 py-0.5 text-[11px] font-medium text-fg-soft whitespace-nowrap'

interface Props {
  via?: AuditVia
  credentialKind?: AuditCredentialKind
  // The key's or the client's row id. Only the admin Audit Log has it; with it,
  // the chip links to that key's or client's row.
  credentialId?: string
}

export function AuditProvenance({ via, credentialKind, credentialId }: Props) {
  const door = via ? DOORS[via] : undefined
  const credential = credentialKind ? CREDENTIALS[credentialKind] : undefined
  if (!door && !credential) return null

  return (
    <span className="inline-flex flex-wrap gap-1 align-middle">
      {door && <span data-provenance className={chip}>{door}</span>}
      {credential && (
        <CredentialChip kind={credentialKind!} label={credential} id={credentialId} />
      )}
    </span>
  )
}

function CredentialChip({ kind, label, id }: { kind: AuditCredentialKind; label: string; id?: string }) {
  if (id && kind === 'api_key') {
    return (
      <Link to="/admin/api-keys" hash={`key-${id}`} aria-label="Show this API key" data-provenance className={`${chip} hover:underline`}>
        {label}
      </Link>
    )
  }
  if (id && kind === 'oauth_client') {
    return (
      <Link to="/admin/oauth-clients" hash={`client-${id}`} aria-label="Show this OAuth client" data-provenance className={`${chip} hover:underline`}>
        {label}
      </Link>
    )
  }
  return <span data-provenance className={chip}>{label}</span>
}
