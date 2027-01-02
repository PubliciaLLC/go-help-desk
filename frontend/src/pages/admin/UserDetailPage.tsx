import { useState } from 'react'
import { authTypeLabel } from '@/lib/authType'
import { useParams, useNavigate, Link } from '@tanstack/react-router'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  getUser, updateUser, adminResetPassword, deleteUser,
  listGroups, addGroupMember, removeGroupMember,
  listUserPasskeys, removeUserPasskey, clearSSOBinding, setDomainExemption, listAPIKeys,
} from '@/api/admin'
import type { Passkey } from '@/api/passkeys'
import { useAuthStore } from '@/store/auth'
import { extractError, extractErrorCode } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { Badge } from '@/components/ui/badge'
import { Spinner } from '@/components/ui/spinner'
import { QueryError } from '@/components/QueryError'
import { UserConnectionsCard } from '@/components/admin/UserConnectionsCard'
import { ArrowLeftIcon, ShieldCheckIcon, ShieldOffIcon, TrashIcon } from 'lucide-react'
import type { AdminUser, Role } from '@/api/types'

const ROLES: Role[] = ['admin', 'staff', 'user']
// A service user is never an administrator: the database refuses it (#420).
const SERVICE_ROLES: Role[] = ['staff', 'user']

function SectionCard({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0 rounded-lg border bg-card">
      <div className="border-b px-5 py-3">
        <h2 className="text-sm font-semibold text-fg-soft">{title}</h2>
      </div>
      <div className="px-5 py-4 space-y-4">{children}</div>
    </div>
  )
}

// How a key is shown when its owner did not name it: its transports, never the
// authenticator model. The same wording as the owner's own Account page.
function keyLabel(p: Passkey): string {
  if (p.name) return p.name
  const t = p.transports?.length ? p.transports.join(', ') : 'unknown'
  return `Unnamed key (${t})`
}

function FieldRow({ label, htmlFor, children }: { label: string; htmlFor: string; children: React.ReactNode }) {
  return (
    <div className="space-y-1">
      <Label htmlFor={htmlFor} className="text-xs text-fg-faint">{label}</Label>
      {children}
    </div>
  )
}

function ProfileCard({ user, onSaved }: { user: AdminUser; onSaved: () => void }) {
  const qc = useQueryClient()
  // Only what has been typed. An untouched field shows, and follows, the user as
  // last read, and is not sent: sending it would undo what another administrator
  // changed since the page opened.
  const [edits, setEdits] = useState<{ display_name?: string; email?: string; role?: Role }>({})
  const displayName = edits.display_name ?? user.display_name
  const email = edits.email ?? user.email
  const role = edits.role ?? user.role
  const [profileError, setProfileError] = useState('')
  const [profileSaved, setProfileSaved] = useState(false)
  const isService = !!user.service_account

  const profileMutation = useMutation({
    // A service user's address has no field, so it is never among the edits.
    mutationFn: (sent: typeof edits) => updateUser(user.id, sent),
    onSuccess: (saved, sent) => {
      // The server trims and lowercases, so show what it stored.
      if (saved) qc.setQueryData(['admin', 'users', user.id], saved)
      // Anything typed while the save was in flight stays.
      setEdits((now) => ({
        display_name: now.display_name === sent.display_name ? undefined : now.display_name,
        email: now.email === sent.email ? undefined : now.email,
        role: now.role === sent.role ? undefined : now.role,
      }))
      setProfileSaved(true)
      setProfileError('')
      setTimeout(() => setProfileSaved(false), 2500)
      onSaved()
    },
    onError: (err) => setProfileError(extractError(err)),
  })

  return (
    <SectionCard title="Profile">
      <FieldRow label="Display name" htmlFor="user-display-name">
        <Input
          id="user-display-name"
          value={displayName}
          onChange={(e) => setEdits({ ...edits, display_name: e.target.value })}
          disabled={user.disabled}
        />
      </FieldRow>
      {!isService && (
        <FieldRow label="Email address" htmlFor="user-email">
          <Input
            id="user-email"
            type="email"
            value={email}
            onChange={(e) => setEdits({ ...edits, email: e.target.value })}
            disabled={user.disabled}
          />
        </FieldRow>
      )}
      <FieldRow label="Role" htmlFor="user-role">
        <Select
          id="user-role"
          value={role}
          onChange={(e) => setEdits({ ...edits, role: e.target.value as Role })}
          disabled={user.disabled}
        >
          {(isService ? SERVICE_ROLES : ROLES).map((r) => (
            <option key={r} value={r} className="capitalize">{r}</option>
          ))}
        </Select>
      </FieldRow>
      {user.disabled && (
        <p className="text-xs text-warning-fg">Enable the account to edit profile fields.</p>
      )}
      {profileError && <p role="alert" className="text-sm text-danger-fg">{profileError}</p>}
      <div className="flex items-center gap-3 pt-1">
        <Button
          size="sm"
          onClick={() => profileMutation.mutate(edits)}
          disabled={profileMutation.isPending || user.disabled}
        >
          {profileMutation.isPending ? 'Saving…' : 'Save profile'}
        </Button>
        {profileSaved && <span className="text-sm text-success-fg">Saved.</span>}
      </div>
    </SectionCard>
  )
}

export function UserDetailPage() {
  const { id } = useParams({ from: '/admin/users/$id' })
  const navigate = useNavigate()
  const qc = useQueryClient()

  // ── Password state ──────────────────────────────────────────────────────────
  const [newPassword, setNewPassword] = useState('')
  const [passwordError, setPasswordError] = useState('')
  // Shared by the account actions below. Each of them could be refused with a
  // reason the server spells out — "this is the only administrator, so it
  // cannot be disabled, demoted or deleted" is the one that bites — and each
  // of them used to drop it: the button said "Disabling…", came back, and the
  // account was still enabled with nothing said. The role change beside them
  // showed its error all along, so the same refusal was explained on one
  // button and swallowed on the next.
  const [actionError, setActionError] = useState('')
  const [passwordSaved, setPasswordSaved] = useState(false)
  // Unticked every time: revoking someone's keys is a decision made for this
  // reset, not a preference that carries over to the next one (#450).
  const [revokeKeys, setRevokeKeys] = useState(false)

  // ── Group state ─────────────────────────────────────────────────────────────
  const [addGroupId, setAddGroupId] = useState('')
  const [groupError, setGroupError] = useState('')

  // ── Delete confirm ──────────────────────────────────────────────────────────
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [confirmDisable, setConfirmDisable] = useState(false)
  const [confirmClearSSO, setConfirmClearSSO] = useState(false)
  // The value the exemption switch was asked to take, while its confirmation is open.
  const [pendingExempt, setPendingExempt] = useState<boolean | null>(null)
  // What the server said about a change that went through (a 200 {warning}).
  const [actionWarning, setActionWarning] = useState('')

  // ── Passkey removal ─────────────────────────────────────────────────────────
  const [pendingKey, setPendingKey] = useState<Passkey | null>(null)
  const [keyError, setKeyError] = useState('')
  // The server refuses both removing your own key and resetting your own MFA
  // here (409 own_account): this route would go around the factor guard the
  // Account page holds. So the page does not offer them.
  const isOwnAccount = useAuthStore((s) => s.user?.id) === id

  const userQuery = useQuery({
    queryKey: ['admin', 'users', id],
    queryFn: () => getUser(id),
  })
  const { data: user, isLoading } = userQuery

  const passkeyCount = user?.passkey_count ?? 0
  const { data: passkeys = [] } = useQuery({
    queryKey: ['admin', 'users', id, 'passkeys'],
    queryFn: () => listUserPasskeys(id),
    enabled: passkeyCount > 0 && !isOwnAccount && !user?.service_account,
  })

  // What disabling takes with it (C-03): every API key the account owns. Read
  // only when the question is asked, from the list an administrator already may
  // read, and counted for this owner.
  const keyList = useQuery({
    queryKey: ['admin', 'api-keys'],
    queryFn: listAPIKeys,
    enabled: confirmDisable,
  })
  const ownedKeys = keyList.data?.filter((k) => k.user_id === id).length

  const { data: allGroups = [] } = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: listGroups,
  })

  function invalidate() {
    qc.invalidateQueries({ queryKey: ['admin', 'users', id] })
    qc.invalidateQueries({ queryKey: ['admin', 'users'] })
    // A group added to (or a disable of) a service user is what clears the
    // "OAuth clients see no tickets" banner; without this it stays up to five
    // minutes after the fix.
    qc.invalidateQueries({ queryKey: ['security-warnings'] })
  }

  // ── Toggle disabled ─────────────────────────────────────────────────────────
  const toggleDisabledMutation = useMutation({
    mutationFn: (disabled: boolean) => updateUser(id, { disabled }),
    onSuccess: () => { setActionError(''); setConfirmDisable(false); invalidate() },
    onError: (err) => { setConfirmDisable(false); setActionError(extractError(err)) },
  })

  // ── Reset MFA ───────────────────────────────────────────────────────────────
  const resetMFAMutation = useMutation({
    mutationFn: () => updateUser(id, { reset_mfa: true }),
    onSuccess: () => { setActionError(''); invalidate() },
    onError: (err) => setActionError(extractError(err)),
  })

  // ── Clear the single sign-on binding ────────────────────────────────────────
  const clearSSOMutation = useMutation({
    mutationFn: () => clearSSOBinding(id),
    onSuccess: () => { setActionError(''); setConfirmClearSSO(false); invalidate() },
    onError: (err) => { setConfirmClearSSO(false); setActionError(extractError(err)) },
  })

  // ── Exempt from the allowed-domain list ─────────────────────────────────────
  const exemptMutation = useMutation({
    mutationFn: (exempt: boolean) => setDomainExemption(id, exempt),
    onSuccess: (warning) => {
      setActionError('')
      setActionWarning(warning ?? '')
      setPendingExempt(null)
      invalidate()
    },
    onError: (err) => { setPendingExempt(null); setActionWarning(''); setActionError(extractError(err)) },
  })

  // ── Remove one passkey ──────────────────────────────────────────────────────
  const removeKeyMutation = useMutation({
    mutationFn: (credId: string) => removeUserPasskey(id, credId),
    onSuccess: () => {
      setKeyError('')
      qc.invalidateQueries({ queryKey: ['admin', 'users', id, 'passkeys'] })
      invalidate()
    },
    onError: (err) => setKeyError(extractError(err)),
  })

  // ── Password reset ──────────────────────────────────────────────────────────
  const passwordMutation = useMutation({
    mutationFn: () => adminResetPassword(id, newPassword, revokeKeys),
    onSuccess: () => {
      setNewPassword('')
      setRevokeKeys(false)
      setPasswordSaved(true)
      setPasswordError('')
      setTimeout(() => setPasswordSaved(false), 2500)
      // An account that had no password has one now.
      invalidate()
    },
    onError: (err) => setPasswordError(extractError(err)),
  })

  // ── Group mutations ─────────────────────────────────────────────────────────
  const addToGroupMutation = useMutation({
    mutationFn: () => addGroupMember(addGroupId, id),
    onSuccess: () => {
      setAddGroupId('')
      setGroupError('')
      invalidate()
    },
    onError: (err) => setGroupError(extractError(err)),
  })

  const removeFromGroupMutation = useMutation({
    mutationFn: (groupId: string) => removeGroupMember(groupId, id),
    onSuccess: () => { setGroupError(''); invalidate() },
    onError: (err) => setGroupError(extractError(err)),
  })

  // ── Delete ──────────────────────────────────────────────────────────────────
  const deleteMutation = useMutation({
    mutationFn: () => deleteUser(id),
    onSuccess: () => navigate({ to: '/admin/users' }),
    // Deleting the only administrator is refused. The dialog used to close
    // on its own and leave the account sitting there.
    onError: () => setConfirmDelete(false),
  })

  if (isLoading) {
    return <Layout><div className="flex justify-center py-16"><Spinner /></div></Layout>
  }
  if (!user) {
    return <Layout><QueryError query={userQuery} what="the user" /></Layout>
  }

  // mfa_enabled is the TOTP flag alone; a passkey is a second factor too.
  const isService = !!user.service_account
  const hasSecondFactor = !isService && (user.mfa_enabled || (user.passkey_count ?? 0) > 0)

  // The server derives auth_type from what the account holds: a "+"-joined list
  // of local, saml and oidc, and "both" for local plus SAML.
  const ssoProviders = isService ? [] : user.auth_type === 'both' ? ['SAML'] : user.auth_type
    .split('+').filter((p) => p === 'saml' || p === 'oidc').map((p) => p.toUpperCase())

  // The server never links an administrator by address, so clearing theirs does
  // not lead to a new link and the text must not promise one.
  const passwordAfterClear = 'They will sign in with their password. Single sign-on is not linked to an administrator by email address.'
  const isAdmin = user.role === 'admin'

  const memberGroupIds = new Set(user.groups.map((g) => g.id))
  const availableGroups = allGroups.filter((g) => !memberGroupIds.has(g.id))

  return (
    <Layout>
      <div className="space-y-6">
        {/* Header */}
        <div>
          <button
            onClick={() => navigate({ to: '/admin/users' })}
            className="mb-3 flex items-center gap-1.5 text-sm text-fg-faint hover:text-fg"
          >
            <ArrowLeftIcon className="h-3.5 w-3.5" />
            Back to Users
          </button>
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="min-w-0 text-2xl font-bold text-fg wrap-anywhere">{user.display_name}</h1>
            {isService && <Badge variant="secondary" className="text-xs">Service</Badge>}
            {user.disabled && (
              <Badge variant="secondary" className="text-xs">Disabled</Badge>
            )}
            {user.domain_exempt && (
              <Badge variant="secondary" className="text-xs">Domain exempt</Badge>
            )}
          </div>
          {isService ? (
            <p className="mt-1 text-sm text-fg-faint">
              The account an OAuth client acts as. It never signs in. Renaming it renames the
              client, its groups are the client&apos;s ticket scope, and disabling it stops the
              client. It is deleted by deleting the client on the{' '}
              <Link to="/admin/oauth-clients" className="text-link hover:underline">
                OAuth clients
              </Link>{' '}
              page.
            </p>
          ) : (
            <p className="mt-1 text-sm text-fg-faint wrap-anywhere">{user.email}</p>
          )}
        </div>

        <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
          {/* ── Profile ──────────────────────────────────────────────────── */}
          {/* Keyed by user, so edits never carry over to another account. */}
          <ProfileCard key={user.id} user={user} onSaved={invalidate} />

          {/* ── Account ──────────────────────────────────────────────────── */}
          <SectionCard title="Account">
            {/* Info grid */}
            <div className="grid grid-cols-2 gap-3 text-sm">
              <div>
                <p className="text-xs text-fg-faint mb-0.5">Member since</p>
                <p className="font-medium text-fg">
                  {new Date(user.created_at).toLocaleDateString(undefined, { dateStyle: 'medium' })}
                </p>
              </div>
              <div>
                <p className="text-xs text-fg-faint mb-0.5">Login type</p>
                <p className="font-medium text-fg">{authTypeLabel(user.auth_type, true)}</p>
              </div>
              {!isService && (
              <div>
                <p className="text-xs text-fg-faint mb-0.5">MFA</p>
                <div className="flex items-center gap-1.5">
                  {hasSecondFactor ? (
                    <>
                      <ShieldCheckIcon className="h-4 w-4 text-success-fg" />
                      <span className="font-medium text-success-fg">Enrolled</span>
                    </>
                  ) : (
                    <>
                      <ShieldOffIcon className="h-4 w-4 text-fg-faint" />
                      <span className="font-medium text-fg-faint">Not enrolled</span>
                    </>
                  )}
                </div>
              </div>
              )}
              <div>
                <p className="text-xs text-fg-faint mb-0.5">Status</p>
                <p className={`font-medium ${user.disabled ? 'text-danger-fg' : 'text-success-fg'}`}>
                  {user.disabled ? 'Disabled' : 'Active'}
                </p>
              </div>
            </div>

            <div className="border-t pt-3 space-y-3">
              {/* Passkeys: one at a time (#615) */}
              {!isService && !isOwnAccount && passkeys.length > 0 && (
                <div className="space-y-2">
                  <p className="text-sm font-medium text-fg-soft">Passkeys</p>
                  <ul className="divide-y rounded-md border">
                    {passkeys.map((p) => (
                      <li key={p.id} className="flex items-center justify-between gap-2 px-4 py-2.5">
                        <div className="min-w-0">
                          <p className="truncate text-sm text-fg" title={keyLabel(p)}>{keyLabel(p)}</p>
                          <p className="text-xs text-fg-faint">
                            {p.backup_eligible ? 'Synced' : 'This device only'}
                            {' · '}
                            added {new Date(p.created_at).toLocaleDateString()}
                            {' · '}
                            {p.last_used_at ? `last used ${new Date(p.last_used_at).toLocaleDateString()}` : 'never used'}
                          </p>
                        </div>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
                          onClick={() => setPendingKey(p)}
                          aria-label={`Remove ${keyLabel(p)}`}
                        >
                          <TrashIcon className="h-4 w-4" />
                        </Button>
                      </li>
                    ))}
                  </ul>
                  {keyError && <p role="alert" className="text-sm text-danger-fg">{keyError}</p>}
                </div>
              )}

              {isOwnAccount && hasSecondFactor && (
                <p className="text-xs text-fg-faint">
                  Manage your own authenticator and passkeys on the Account page. Another administrator can reset yours.
                </p>
              )}

              {/* MFA reset */}
              {hasSecondFactor && !isOwnAccount && (
                <div className="flex items-center justify-between">
                  <div>
                    <p className="text-sm font-medium text-fg-soft">Reset MFA</p>
                    <p className="text-xs text-fg-faint">Clears the authenticator and every passkey, and signs them out everywhere. If their role requires a second step, they set up a new one at their next sign-in; otherwise they sign in with a password.</p>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => resetMFAMutation.mutate()}
                    disabled={resetMFAMutation.isPending}
                  >
                    {resetMFAMutation.isPending ? 'Resetting…' : 'Reset MFA'}
                  </Button>
                </div>
              )}

              {/* Single sign-on binding */}
              {ssoProviders.length > 0 && (
                <div className="flex items-center justify-between">
                  <div>
                    <p className="text-sm font-medium text-fg-soft">Single sign-on binding</p>
                    <p className="text-xs text-fg-faint">Tied to {ssoProviders.join(' and ')}. An account that is bound to one provider is refused when it signs in through the other. {isAdmin ? passwordAfterClear : 'Clearing the binding lets the next sign-in link it again.'}</p>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => setConfirmClearSSO(true)}
                    disabled={clearSSOMutation.isPending}
                  >
                    Clear binding
                  </Button>
                </div>
              )}

              {actionError && (
                <p role="alert" className="text-sm text-danger-fg">{actionError}</p>
              )}
              {actionWarning && (
                <p role="status" className="text-sm text-warning-fg">{actionWarning}</p>
              )}

              {/* Exempt from the allowed-domain list: an administrator's, set by another */}
              {user.role === 'admin' && !isService && (
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <Label htmlFor="domain-exempt" className="text-sm font-medium text-fg-soft">
                      Exempt from the allowed-domain list
                    </Label>
                    <p className="text-xs text-fg-faint">
                      When this is on, this administrator can sign in through SAML or OIDC with an address that is not on the list in{' '}
                      <Link to="/admin/settings/authentication" className="underline">Admin → System → Authentication → General → Allowed email domains</Link>
                      . Use it for a break-glass account. Changing it asks you to confirm your identity.
                    </p>
                    {isOwnAccount && (
                      <p className="mt-1 text-xs text-fg-faint">Another administrator must change this.</p>
                    )}
                  </div>
                  <input
                    id="domain-exempt"
                    type="checkbox"
                    className="mt-1 h-4 w-4"
                    checked={!!user.domain_exempt}
                    disabled={isOwnAccount || exemptMutation.isPending}
                    onChange={(e) => { setActionWarning(''); setPendingExempt(e.target.checked) }}
                  />
                </div>
              )}

              {/* Enable / Disable */}
              <div className="flex items-center justify-between">
                <div>
                  <p className="text-sm font-medium text-fg-soft">
                    {user.disabled ? 'Enable account' : 'Disable account'}
                  </p>
                  <p className="text-xs text-fg-faint">
                    {isService
                      ? user.disabled
                        ? 'Let the OAuth client work again.'
                        : 'Stops the OAuth client: its requests are refused until this is enabled again.'
                      : user.disabled
                        ? 'Allow this user to sign in again.'
                        : 'Prevent this user from signing in. Tickets and history are preserved.'}
                  </p>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  className={user.disabled ? 'text-success-fg border-success-border hover:bg-success-soft' : 'text-danger-fg border-danger-border hover:bg-danger-soft hover:text-danger-fg-strong'}
                  onClick={() => {
                    // Enabling and stopping an OAuth client are plain. Disabling a
                    // person takes their API keys and pauses their webhooks, so it asks.
                    if (!user.disabled && !isService) setConfirmDisable(true)
                    else toggleDisabledMutation.mutate(!user.disabled)
                  }}
                  disabled={toggleDisabledMutation.isPending}
                >
                  {toggleDisabledMutation.isPending
                    ? '…'
                    : user.disabled ? 'Enable' : 'Disable'}
                </Button>
              </div>

              {/* Password: reset it, or set a first one for an account without */}
              {!isService && isOwnAccount && (
                <p className="border-t pt-3 text-sm text-fg-muted">
                  Change your own password on your Account page. If you do not have it, another
                  administrator can set one from this page.
                </p>
              )}
              {!isService && !isOwnAccount && (
                <div className="space-y-2 border-t pt-3">
                  <p className="text-sm font-medium text-fg-soft">
                    {user.has_password ? 'Reset password' : 'Set a password'}
                  </p>
                  {user.first_password_pending && (
                    <p className="text-sm text-fg-muted">
                      This person has not chosen a password yet. They can with Forgot password, or
                      you can set one here. While SAML is required for staff and users, only
                      administrators can sign in with a password.
                    </p>
                  )}
                  {!user.has_password && !user.first_password_pending && (
                    <p className="text-sm text-fg-muted">
                      This account has no password. One you set here is a second way to sign in,
                      beside single sign-on if the account uses it. While SAML is required for
                      staff and users, only administrators can sign in with a password.
                    </p>
                  )}
                  <p className="text-sm text-fg-muted">
                    The password you set is temporary: the person must change it at their next
                    sign-in with a password. Tell them to expect the prompt.
                  </p>
                  <div className="flex gap-2">
                    <Input
                      type="password"
                      autoComplete="new-password"
                      data-1p-ignore
                      data-lpignore="true"
                      data-bwignore="true"
                      data-form-type="other"
                      placeholder="New password"
                      value={newPassword}
                      onChange={(e) => setNewPassword(e.target.value)}
                      className="flex-1"
                    />
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => passwordMutation.mutate()}
                      disabled={passwordMutation.isPending || !newPassword}
                    >
                      {passwordMutation.isPending ? 'Setting…' : 'Set password'}
                    </Button>
                  </div>
                  <label className="flex items-center gap-2 text-sm text-fg-muted">
                    <input
                      type="checkbox"
                      className="h-4 w-4 rounded border-border-strong"
                      checked={revokeKeys}
                      onChange={(e) => setRevokeKeys(e.target.checked)}
                    />
                    Also revoke this person&apos;s API keys
                  </label>
                  {passwordError && <p role="alert" className="text-sm text-danger-fg">{passwordError}</p>}
                  {passwordSaved && <p className="text-sm text-success-fg">Password updated. The person must change it at their next sign-in.</p>}
                </div>
              )}
            </div>
          </SectionCard>
        </div>

        {/* ── Connected apps. A service account is an OAuth client's user and cannot approve one. */}
        {!isService && <UserConnectionsCard userId={id} name={user.display_name} />}

        {/* ── Groups ─────────────────────────────────────────────────────── */}
        <SectionCard title="Groups">
          {user.groups.length === 0 ? (
            <p className="text-sm text-fg-faint">Not a member of any groups.</p>
          ) : (
            <div className="divide-y rounded-md border">
              {user.groups.map((g) => (
                <div key={g.id} className="flex items-center justify-between gap-2 px-4 py-2.5">
                  <div className="min-w-0 wrap-anywhere">
                    <span className="text-sm font-medium text-fg">{g.name}</span>
                    {g.description && (
                      <span className="ml-2 text-xs text-fg-faint">{g.description}</span>
                    )}
                  </div>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="shrink-0 text-fg-faint hover:text-danger-fg"
                    onClick={() => removeFromGroupMutation.mutate(g.id)}
                    disabled={removeFromGroupMutation.isPending}
                  >
                    Remove
                  </Button>
                </div>
              ))}
            </div>
          )}

          {availableGroups.length > 0 && (
            <div className="flex gap-2 pt-1">
              <Select
                aria-label="Add to group"
                value={addGroupId}
                onChange={(e) => setAddGroupId(e.target.value)}
                className="min-w-0 flex-1"
              >
                <option value="">Add to group…</option>
                {availableGroups.map((g) => (
                  <option key={g.id} value={g.id}>{g.name}</option>
                ))}
              </Select>
              <Button
                size="sm"
                onClick={() => addToGroupMutation.mutate()}
                disabled={!addGroupId || addToGroupMutation.isPending}
              >
                {addToGroupMutation.isPending ? 'Adding…' : 'Add'}
              </Button>
            </div>
          )}
          {groupError && <p role="alert" className="text-sm text-danger-fg">{groupError}</p>}
        </SectionCard>

        {/* ── Danger zone ─────────────────────────────────────────────────── */}
        <div className="rounded-lg border border-danger-border bg-danger-soft px-5 py-4">
          <h2 className="text-sm font-semibold text-danger-fg-strong mb-1">Danger zone</h2>
          <p className="text-sm text-danger-fg-strong mb-3">
            Permanently deletes this account. Tickets and replies they created are preserved but
            will show a removed user. This cannot be undone — disable the account instead if
            you may need to restore access.
          </p>
          {deleteMutation.isError && (
            <p role="alert" className="text-sm font-medium text-danger-fg-strong mb-3">
              {extractError(deleteMutation.error)}
              {extractErrorCode(deleteMutation.error) === 'service_account' && (
                <>
                  {' '}
                  <Link to="/admin/oauth-clients" className="underline">
                    Go to OAuth clients
                  </Link>
                </>
              )}
            </p>
          )}
          <Button
            size="sm"
            variant="outline"
            className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
            onClick={() => setConfirmDelete(true)}
          >
            Delete user
          </Button>
        </div>
      </div>
      <ConfirmDialog
        open={confirmDisable}
        onOpenChange={setConfirmDisable}
        title={`Disable "${user?.display_name ?? 'this account'}"?`}
        description={
          <>
            <span className="block">They can no longer sign in. Tickets and history are preserved.</span>
            {keyList.isPending ? (
              <span className="mt-2 block">Counting their API keys…</span>
            ) : ownedKeys === undefined ? (
              <span className="mt-2 block">
                This also deletes any API keys they hold; webhooks they set up with those keys stop until an administrator re-approves them.
              </span>
            ) : ownedKeys > 0 ? (
              <span className="mt-2 block">
                This also deletes their {ownedKeys} API {ownedKeys === 1 ? 'key' : 'keys'}; webhooks they set up with those keys stop until an administrator re-approves them.
              </span>
            ) : null}
          </>
        }
        confirmLabel="Disable"
        isPending={toggleDisabledMutation.isPending || keyList.isPending}
        onConfirm={() => toggleDisabledMutation.mutate(true)}
      />
      <ConfirmDialog
        open={confirmClearSSO}
        onOpenChange={setConfirmClearSSO}
        title={`Clear the single sign-on binding of "${user?.display_name ?? 'this account'}"?`}
        description={`Their password, authenticator, role and tickets are not touched, and nobody is signed out. ${isAdmin
          ? passwordAfterClear
          : 'The next time they sign in through single sign-on, the account is linked to that sign-in again, by its email address.'}`}
        confirmLabel="Clear"
        isPending={clearSSOMutation.isPending}
        onConfirm={() => clearSSOMutation.mutate()}
      />
      <ConfirmDialog
        open={pendingExempt !== null}
        onOpenChange={(open) => !open && setPendingExempt(null)}
        title={pendingExempt
          ? `Exempt "${user?.display_name ?? 'this administrator'}" from the allowed-domain list?`
          : `End the exemption of "${user?.display_name ?? 'this administrator'}"?`}
        description={pendingExempt
          ? 'They will be able to sign in through single sign-on with an address that is not on the list. Nothing else about their sign-in changes: a disabled account, Require SAML and second factors apply as before.'
          : 'If their address is not on the list, they can no longer sign in through single sign-on.'}
        confirmLabel={pendingExempt ? 'Exempt' : 'End exemption'}
        isPending={exemptMutation.isPending}
        onConfirm={() => { if (pendingExempt !== null) exemptMutation.mutate(pendingExempt) }}
      />
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Permanently delete "${user?.display_name ?? 'user'}"?`}
        description="Their tickets and replies are preserved but show as a removed user. This cannot be undone."
        confirmLabel="Delete user"
        isPending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
      <ConfirmDialog
        open={pendingKey !== null}
        onOpenChange={(open) => !open && setPendingKey(null)}
        title="Remove this passkey?"
        description={
          pendingKey
            ? `"${keyLabel(pendingKey)}" will stop working, and ${user?.display_name ?? 'this person'} will be signed out everywhere. Their other keys and authenticator are not touched.`
            : undefined
        }
        confirmLabel="Remove"
        onConfirm={() => {
          if (pendingKey) removeKeyMutation.mutate(pendingKey.id)
          setPendingKey(null)
        }}
      />
    </Layout>
  )
}
