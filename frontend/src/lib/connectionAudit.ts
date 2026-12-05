import { accessWords } from '@/lib/connections'

// What an audit entry about a connection says. The diff view lists only
// keys that changed between two sides, and these entries have one side (an
// approval has only "after", a revocation only "before"), so without this line
// a row would not say which app or why. The keys are on the server's allow-list
// (audit.shownKeys); every value is shown as text.

const GRANT_ACTIONS = new Set(['connection_approved', 'connection_revoked'])

/** Whether this entry is one of the connection entries this file words. */
export function isConnectionEntity(entityType: string, action: string): boolean {
  return (
    (entityType === 'oauth_grant' && GRANT_ACTIONS.has(action)) ||
    (entityType === 'oauth_connections' && action === 'all_connections_revoked') ||
    (entityType === 'user' && action === 'connections_revoked')
  )
}

// Why one connection ended (entity oauth_grant).
const GRANT_REASONS: Record<string, string> = {
  owner: 'ended by its owner',
  owner_sign_out: 'ended when its owner signed out everywhere',
  admin: 'ended by an administrator',
  admin_app: 'ended by an administrator, for everyone who held it',
  client: 'revoked by the app itself',
  refresh_reused: 'ended because a refresh token was used twice',
  code_replayed: 'ended because an authorization code was used twice',
  replaced: 'replaced by a newer connection to the same app',
}

// Why all of one person's connections ended (entity user).
const PERSON_REASONS: Record<string, string> = {
  role_change: 'the account’s role changed',
  disabled: 'the account was disabled',
  deleted: 'the account was deleted',
  password_reset: 'the password was reset',
  mfa_reset: 'the second factor was reset',
  unlocked: 'the account was unlocked',
  owner_password: 'its owner changed their password',
  owner_sign_out: 'its owner signed out everywhere',
  passkey_removed_by_admin: 'an administrator removed a passkey',
  passkey_suspect: 'a passkey may have been copied',
  factor_enrolled: 'its owner added a first second factor',
  owner_factor_change: 'its owner changed a second factor and disconnected them',
  admin: 'an administrator ended them',
  owner: 'its owner ended them',
}

function str(side: Record<string, unknown> | null | undefined, key: string): string {
  const v = side?.[key]
  return typeof v === 'string' ? v : ''
}

const plural = (n: number) => `${n} ${n === 1 ? 'connection' : 'connections'}`

/**
 * One line for a connection entry, or '' when there is nothing to add. `before`
 * is the connection as it was (a revocation), `after` as it became (an approval,
 * and the counts).
 */
export function connectionAuditLine(
  entityType: string,
  action: string,
  before: Record<string, unknown> | null | undefined,
  after: Record<string, unknown> | null | undefined,
): string {
  if (!isConnectionEntity(entityType, action)) return ''
  const side = after ?? before

  if (entityType === 'oauth_grant') {
    const where = str(side, 'redirect_kind') === 'loopback' ? 'an app on this computer' : str(side, 'redirect_host')
    const scopes = str(side, 'scopes')
    const reason = str(side, 'connection_reason')
    return [
      str(side, 'client_name'),
      where,
      scopes === '' ? '' : accessWords(scopes.split(',')),
      reason === '' ? '' : (GRANT_REASONS[reason] ?? reason),
    ].filter(Boolean).join(' · ')
  }

  const n = side?.connections_revoked
  if (typeof n !== 'number') return ''
  if (entityType === 'oauth_connections') return `${plural(n)} ended`
  const reason = str(side, 'connection_reason')
  return reason === '' ? `${plural(n)} ended` : `${plural(n)} ended: ${PERSON_REASONS[reason] ?? reason}`
}
