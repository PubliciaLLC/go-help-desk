import { useEffect, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listAPIKeys, createAPIKey, deleteAPIKey, listScopes, listUsersPage } from '@/api/admin'
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { ScopePicker } from '@/components/admin/ScopePicker'
import { ExpiryField } from '@/components/admin/ExpiryField'
import { expiryToISO, maxExpiryDate, pastLimit, DEFAULT_MAX_YEARS } from '@/lib/expiry'
import { useAuthStore } from '@/store/auth'
import { ExpiryCell } from '@/components/admin/ExpiryCell'
import { TokenBanner } from '@/components/admin/TokenBanner'
import { KeyLimits } from '@/components/admin/KeyLimits'
import { Link } from '@tanstack/react-router'
import { useLinkedRow } from '@/hooks/useLinkedRow'
import { PlusIcon, KeyIcon } from 'lucide-react'
import type { AdminUser, APIKey } from '@/api/types'

// Pick the account a key is issued for (#450). Searched rather than listed: a
// help desk can have thousands of requesters, and the user list is paged.
function OwnerPicker({
  value,
  onChange,
  disabled,
}: {
  value: AdminUser | null
  onChange: (u: AdminUser | null) => void
  disabled?: boolean
}) {
  const [text, setText] = useState('')
  const [q, setQ] = useState('')

  // Waits for a pause in typing so each keystroke is not a request.
  useEffect(() => {
    const t = setTimeout(() => setQ(text.trim()), 250)
    return () => clearTimeout(t)
  }, [text])

  const { data } = useQuery({
    queryKey: ['admin', 'users', 'issue-for', q],
    queryFn: () => listUsersPage(1, { q, role: 'staff', serviceAccount: false }),
    enabled: q.length >= 2 && value === null,
  })
  // Staff only, and people only (#450): an administrator issues for a staff
  // member or for themselves (leave this empty); a requester or a service
  // account cannot own a key. The query says so, and the server enforces it.
  // A disabled account's keys are refused on every request, so it is not a
  // sensible owner, and the server refuses it.
  const matches = (data?.users ?? []).filter((u) => !u.disabled)

  if (value) {
    return (
      <div className="text-sm text-fg-soft">
        <span className="font-medium">Issue for</span>{' '}
        {value.display_name} ({value.email}, {value.role}){' '}
        <button type="button" className="text-xs text-link hover:underline" onClick={() => { onChange(null); setText('') }}>
          Change
        </button>
      </div>
    )
  }
  return (
    <div className="space-y-1">
      <label className="block text-sm text-fg-soft">
        <span className="font-medium">Issue for</span>
        <span className="ml-2 text-xs text-fg-faint">optional — search by name or email; leave empty to make a key for yourself</span>
        <Input
          value={text}
          onChange={(e) => setText(e.target.value)}
          disabled={disabled}
          className="mt-1 max-w-xs"
        />
      </label>
      {matches.length > 0 && (
        <ul role="listbox" aria-label="Matching accounts" className="max-w-xs rounded border bg-card divide-y text-sm">
          {matches.map((u) => (
            <li key={u.id} role="presentation">
              <button type="button" role="option" aria-selected={false} className="w-full px-3 py-1.5 text-left hover:bg-subtle" onClick={() => onChange(u)}>
                {u.display_name} <span className="text-xs text-fg-faint">{u.email} · {u.role}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function APIKeysPage() {
  const qc = useQueryClient()
  const [newName, setNewName] = useState('')
  const [newScopes, setNewScopes] = useState<string[]>([])
  const maxYears = useAuthStore((s) => s.user?.api_key_max_lifetime_years) ?? DEFAULT_MAX_YEARS
  // Starts at the longest allowed, so the usual key needs no thought and a
  // longer one is a choice. Empty when there is no limit: never expires.
  const [newExpires, setNewExpires] = useState(() => maxExpiryDate(maxYears))
  const [issueFor, setIssueFor] = useState<AdminUser | null>(null)
  const [createError, setCreateError] = useState('')
  const [newToken, setNewToken] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<APIKey | null>(null)

  const { data: keys = [], isLoading } = useQuery({
    queryKey: ['admin', 'api-keys'],
    queryFn: listAPIKeys,
  })
  // An audit entry's chip links here with the key's row in the address.
  const linked = useLinkedRow(!isLoading)

  // Served by the API rather than hard-coded here, so the picker cannot offer a
  // scope the server does not enforce, or omit one it does.
  // The scopes the key's owner could use: all of them for the administrator,
  // staff's for a staff member (#450). The server checks again.
  const ownerRole = issueFor ? 'staff' : undefined
  const { data: catalogue = [] } = useQuery({
    queryKey: ['admin', 'scopes', ownerRole ?? 'all'],
    queryFn: () => listScopes(ownerRole),
  })
  // Whatever was ticked for a different owner and this one cannot carry goes.
  const offered = new Set(catalogue.map((c) => c.scope))
  const scopesShown = newScopes.filter((sc) => offered.size === 0 || offered.has(sc))

  const createMutation = useMutation({
    mutationFn: () => createAPIKey({
      name: newName.trim(),
      scopes: scopesShown,
      expires_at: expiryToISO(newExpires, maxYears),
      user_id: issueFor?.id,
    }),
    onSuccess: (res) => {
      setNewName('')
      setNewScopes([])
      setNewExpires(maxExpiryDate(maxYears))
      setIssueFor(null)
      setCreateError('')
      setNewToken(res.token)
      qc.invalidateQueries({ queryKey: ['admin', 'api-keys'] })
    },
    onError: (err) => setCreateError(extractError(err)),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteAPIKey(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'api-keys'] })
      setPendingDelete(null)
    },
  })

  function fmt(date?: string) {
    if (!date) return '—'
    return new Date(date).toLocaleDateString()
  }

  return (
    <Layout>
      <div className="space-y-6">
        <div>
          <h1 className="text-2xl font-bold text-fg">API Keys</h1>
          <p className="mt-1 text-sm text-fg-faint">
            API keys allow external services (Hermes, scripts, integrations) to authenticate with the REST API and MCP server.
          </p>
        </div>

        {newToken && (
          <TokenBanner token={newToken} onDismiss={() => setNewToken(null)} />
        )}

        <div className="rounded-lg border bg-card p-4">
          <p className="mb-3 text-sm font-medium text-fg-soft">Create new key</p>
          <div className="space-y-4">
            <Input
              placeholder="Key name (e.g. Hermes, email-bridge)"
              value={newName}
              onChange={(e) => { setNewName(e.target.value); setCreateError('') }}
              maxLength={100}
              className="max-w-xs"
            />

            <OwnerPicker value={issueFor} onChange={setIssueFor} disabled={createMutation.isPending} />

            {/* Before the scopes (DESIGN, the key-creation screens): no scope lifts these. */}
            <KeyLimits />

            <ScopePicker
              catalogue={catalogue}
              selected={scopesShown}
              onChange={setNewScopes}
              disabled={createMutation.isPending}
            />

            <ExpiryField value={newExpires} onChange={setNewExpires} maxYears={maxYears} disabled={createMutation.isPending} />

            <Button
              onClick={() => createMutation.mutate()}
              disabled={
                !newName.trim() || scopesShown.length === 0 || createMutation.isPending ||
                (maxYears !== -1 && !newExpires) || pastLimit(newExpires, maxYears)
              }
            >
              <PlusIcon className="mr-2 h-4 w-4" />
              {createMutation.isPending ? 'Creating…' : 'Create'}
            </Button>

          </div>
          {createError && <p role="alert" className="mt-2 text-sm text-danger-fg">{createError}</p>}
        </div>

        {isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (
          <div className="rounded-lg border bg-card overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs text-fg-faint uppercase">
                <tr>
                  <th className="px-4 py-3 text-left">Name</th>
                  <th className="px-4 py-3 text-left">Owner</th>
                  <th className="px-4 py-3 text-left">Permissions</th>
                  <th className="px-4 py-3 text-left">Created</th>
                  <th className="px-4 py-3 text-left">Last used</th>
                  <th className="px-4 py-3 text-left">Expires</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {keys.map((k) => (
                  // id: the anchor an audit entry's credential chip links to; the hook
                  // finds it once the rows are here and marks it.
                  <tr
                    key={k.id} id={`key-${k.id}`}
                    data-linked={linked === `key-${k.id}` ? 'true' : undefined}
                    className="hover:bg-subtle data-[linked=true]:bg-info-soft"
                  >
                    <td className="px-4 py-3 font-medium text-fg">
                      <span className="flex items-center gap-2">
                        <KeyIcon className="h-3.5 w-3.5 text-fg-faint shrink-0" />
                        <span className="min-w-0 wrap-anywhere">{k.name}</span>
                      </span>
                    </td>
                    <td className="px-4 py-3">
                      <div className="text-fg wrap-anywhere">{k.owner_name}</div>
                      <div className="text-xs text-fg-faint wrap-anywhere">{k.owner_email}</div>
                      {k.created_by && k.created_by !== k.user_id && (
                        <div className="text-xs text-fg-faint">Issued on their behalf</div>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      {k.scopes?.length ? (
                        <div className="flex flex-wrap gap-1">
                          {k.scopes.map((sc) => (
                            <span key={sc} className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft">
                              {sc}
                            </span>
                          ))}
                        </div>
                      ) : (
                        <span className="text-xs text-warning-fg">
                          None — this key is refused everywhere
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-fg-faint">{fmt(k.created_at)}</td>
                    <td className="px-4 py-3 text-fg-faint">{fmt(k.last_used_at)}</td>
                    <td className="px-4 py-3 text-fg-faint">
                      <ExpiryCell expiresAt={k.expires_at} beyondLimit={k.beyond_limit} />
                    </td>
                    <td className="px-4 py-3 text-right whitespace-nowrap">
                      <Link
                        to="/admin/audit"
                        search={{ credential_id: k.id }}
                        className="mr-3 text-sm text-link hover:underline"
                      >
                        What this key did
                      </Link>
                      <Button
                        size="sm"
                        variant="outline"
                        className="text-danger-fg border-danger-border hover:bg-danger-soft"
                        onClick={() => setPendingDelete(k)}
                        disabled={deleteMutation.isPending}
                      >
                        Revoke
                      </Button>
                    </td>
                  </tr>
                ))}
                {keys.length === 0 && (
                  <tr>
                    <td colSpan={7} className="px-4 py-8 text-center text-fg-faint">
                      No API keys yet.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) { setPendingDelete(null); deleteMutation.reset() } }}
        error={deleteMutation.isError ? extractError(deleteMutation.error) : undefined}
        title={`Revoke key "${pendingDelete?.name ?? ''}"?`}
        description="Any service using this key will immediately lose access. This cannot be undone."
        confirmLabel="Revoke"
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
