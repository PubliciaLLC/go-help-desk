import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyIcon, PlusIcon } from 'lucide-react'
import { createMyAPIKey, deleteMyAPIKey, listMyAPIKeys, listMyAPIKeyScopes } from '@/api/apikeys'
import { extractError } from '@/api/client'
import { ScopePicker } from '@/components/admin/ScopePicker'
import { ExpiryField } from '@/components/admin/ExpiryField'
import { ExpiryCell } from '@/components/admin/ExpiryCell'
import { expiryToISO, maxExpiryDate, pastLimit, DEFAULT_MAX_YEARS } from '@/lib/expiry'
import { TokenBanner } from '@/components/admin/TokenBanner'
import { KeyLimits } from '@/components/admin/KeyLimits'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'
import type { MyAPIKey } from '@/api/types'
import { showsApiKeys } from '@/lib/apiKeysSection'
import { useAuthStore } from '@/store/auth'

// The caller's own API keys (#450).
//
// Every role lists and revokes its own keys (1.3.0), so the section is for any
// signed-in person who holds one. It is shown to administrators, to staff who
// may create keys, and to anybody who already has one: an administrator can
// issue a key for staff, and an upgraded install may still hold a requester's.
// They must be able to see and revoke it whatever the setting says. Creating is
// the form, and the server says who gets it (`can_create_api_keys`, which a
// requester's /me does not carry).

function fmt(date?: string) {
  return date ? new Date(date).toLocaleDateString() : '—'
}

// What the section needs to know of the form: whether it differs from its empty
// state (asks before a discard), and whether a create is in flight (Cancel waits).
type FormState = { dirty: boolean; busy: boolean }

function Form({ onCreated, onCancel, onState }: {
  onCreated: (token: string) => void
  onCancel: () => void
  onState: (s: FormState) => void
}) {
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [scopes, setScopes] = useState<string[]>([])
  const maxYears = useAuthStore((s) => s.user?.api_key_max_lifetime_years) ?? DEFAULT_MAX_YEARS
  // Starts at the longest allowed; empty when there is no limit.
  // The default expiry is the one the form was opened with: a page left open
  // across midnight does not then ask to discard an untouched form.
  const [baseline] = useState(() => maxExpiryDate(maxYears))
  const [expires, setExpires] = useState(baseline)
  const [error, setError] = useState('')

  // Served by the API for this role, so the picker offers what will be accepted.
  const { data: catalogue = [] } = useQuery({ queryKey: ['me', 'api-key-scopes'], queryFn: listMyAPIKeyScopes })

  const create = useMutation({
    mutationFn: () => createMyAPIKey({ name: name.trim(), scopes, expires_at: expiryToISO(expires, maxYears) }),
    onSuccess: (res) => {
      setName('')
      setScopes([])
      setExpires(maxExpiryDate(maxYears))
      setError('')
      onCreated(res.token)
      qc.invalidateQueries({ queryKey: ['me', 'api-keys'] })
    },
    onError: (err) => setError(extractError(err)),
  })

  useEffect(() => {
    onState({
      dirty: name !== '' || scopes.length > 0 || expires !== baseline,
      busy: create.isPending,
    })
  }, [name, scopes, expires, create.isPending, baseline, onState])

  return (
    <div className="space-y-4">
      <Input
        placeholder="Key name (e.g. my script)"
        value={name}
        onChange={(e) => { setName(e.target.value); setError('') }}
        maxLength={100}
        className="max-w-xs"
      />
      {/* Before the scopes (DESIGN, the key-creation screens): no scope lifts these. */}
      <KeyLimits />
      <ScopePicker catalogue={catalogue} selected={scopes} onChange={setScopes} disabled={create.isPending} />
      <ExpiryField value={expires} onChange={setExpires} maxYears={maxYears} disabled={create.isPending} />
      <div className="flex gap-2">
        <Button className="pointer-coarse:min-h-11" onClick={() => create.mutate()} disabled={
            !name.trim() || scopes.length === 0 || create.isPending ||
            (maxYears !== -1 && !expires) || pastLimit(expires, maxYears)
          }>
          <PlusIcon className="mr-2 h-4 w-4" />
          {create.isPending ? 'Creating…' : 'Create key'}
        </Button>
        <Button
          variant="outline"
          className="pointer-coarse:min-h-11"
          onClick={onCancel}
          disabled={create.isPending}
        >
          Cancel
        </Button>
      </div>
      {error && <p role="alert" className="text-sm text-danger-fg">{error}</p>}
    </div>
  )
}

export function ApiKeysSection() {
  const user = useAuthStore((s) => s.user)
  const qc = useQueryClient()
  const [token, setToken] = useState<string | null>(null)
  const [pending, setPending] = useState<MyAPIKey | null>(null)
  // Closing the form unmounts it, so what was typed is discarded with it; the
  // discard only has to forget that it was dirty.
  const [formState, setFormState] = useState<FormState>({ dirty: false, busy: false })
  const create = useCreateDisclosure({
    addLabel: 'Add new key',
    discard: () => setFormState({ dirty: false, busy: false }),
    isDirty: () => formState.dirty,
    busy: formState.busy,
  })

  const keysQuery = useQuery({
    queryKey: ['me', 'api-keys'],
    queryFn: listMyAPIKeys,
    enabled: user !== null,
  })
  const keys = keysQuery.data ?? []

  const revoke = useMutation({
    mutationFn: (id: string) => deleteMyAPIKey(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['me', 'api-keys'] })
      setPending(null)
    },
  })

  const canCreate = user?.can_create_api_keys === true
  if (!showsApiKeys(user, keysQuery)) return null

  return (
    <section id="api-keys" className="rounded-lg border bg-card">
      <div className="flex items-start gap-3 border-b p-4">
        <div className="mt-0.5 text-fg-faint"><KeyIcon className="h-4 w-4" /></div>
        <div className="min-w-0">
          <h2 className="text-sm font-semibold text-fg">API keys</h2>
          <p className="mt-0.5 text-xs text-fg-faint">
            For your own scripts and tools. A key acts as you, with at most the permissions you choose here.
          </p>
        </div>
        {canCreate && (
          <Button id={create.triggerId} className="ml-auto shrink-0 pointer-coarse:min-h-11" {...create.buttonProps}>
            {!create.open && <PlusIcon className="mr-2 h-4 w-4" />}
            {create.label}
          </Button>
        )}
      </div>
      <div className="space-y-4 p-4">
        <CreateStatus message={create.status} />
        {token && (
          <div id={create.resultId} tabIndex={-1} className="focus:outline-none">
            <TokenBanner token={token} onDismiss={() => setToken(null)} />
          </div>
        )}

        {canCreate ? (
          create.open && (
            <div {...create.panelProps}>
              <Form
                onCreated={(t) => {
                  setToken(t)
                  // Reset here, so the header is not disabled for a render when the form reopens.
                  setFormState({ dirty: false, busy: false })
                  create.done('Key created')
                }}
                onCancel={create.requestCancel}
                onState={setFormState}
              />
            </div>
          )
        ) : (
          <p className="text-sm text-fg-muted">
            {user?.role === 'staff'
              ? 'An administrator has not allowed staff to create their own API keys. You can still revoke the ones below.'
              : 'Your account cannot create API keys. You can still revoke the ones below.'}
          </p>
        )}

        {canCreate && keysQuery.isSuccess && keys.length === 0 && (
          <div>
            <p className="text-sm text-fg-faint">
              No API keys yet. A key lets a script or tool sign in to the REST API and MCP server as you, with only the permissions you give it.
            </p>
            {!create.open && (
              <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                <PlusIcon className="mr-2 h-4 w-4" />
                Add new key
              </Button>
            )}
          </div>
        )}

        {keys.length > 0 && (
          <table className="w-full text-sm">
            <thead className="text-xs uppercase text-fg-faint">
              <tr>
                <th className="py-2 text-left">Name</th>
                <th className="py-2 text-left">Permissions</th>
                <th className="py-2 text-left">Last used</th>
                <th className="py-2 text-left">Expires</th>
                <th className="py-2 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {keys.map((k) => (
                <tr key={k.id}>
                  <td className="py-2 font-medium text-fg">
                    {k.name}
                    {k.created_by && k.created_by !== k.user_id && (
                      <div className="text-xs font-normal text-fg-faint">Issued for you by an administrator</div>
                    )}
                  </td>
                  <td className="py-2">
                    <div className="flex flex-wrap gap-1">
                      {k.scopes.map((sc) => (
                        <span key={sc} className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft">{sc}</span>
                      ))}
                    </div>
                  </td>
                  <td className="py-2 text-fg-faint">{fmt(k.last_used_at)}</td>
                  <td className="py-2 text-fg-faint"><ExpiryCell expiresAt={k.expires_at} beyondLimit={k.beyond_limit} /></td>
                  <td className="py-2 text-right">
                    <Button
                      size="sm"
                      variant="outline"
                      className="text-danger-fg border-danger-border hover:bg-danger-soft hover:text-danger-fg-strong"
                      onClick={() => setPending(k)}
                    >
                      Revoke
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <ConfirmDialog {...create.discardProps} />

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => { if (!open) { setPending(null); revoke.reset() } }}
        error={revoke.isError ? extractError(revoke.error) : undefined}
        title={`Revoke key "${pending?.name ?? ''}"?`}
        description="Anything using this key will immediately lose access. This cannot be undone."
        confirmLabel="Revoke"
        isPending={revoke.isPending}
        onConfirm={() => { if (pending) revoke.mutate(pending.id) }}
      />
    </section>
  )
}
