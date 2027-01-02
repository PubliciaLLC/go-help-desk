import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { listOAuthClients, createOAuthClient, deleteOAuthClient, rotateOAuthClientSecret, listScopes } from '@/api/admin'
import { extractError } from '@/api/client'
import { Layout } from '@/components/Layout'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useLinkedRow } from '@/hooks/useLinkedRow'
import { ScopePicker } from '@/components/admin/ScopePicker'
import { useCreateDisclosure } from '@/components/admin/useCreateDisclosure'
import { CreateStatus } from '@/components/admin/CreateStatus'
import { PlusIcon, CopyIcon, PlugIcon } from 'lucide-react'
import type { OAuthClient } from '@/api/types'

function SecretBanner({
  clientID,
  secret,
  heading = 'Client created — copy the secret now',
  onDismiss,
}: {
  clientID: string
  secret: string
  heading?: string
  onDismiss: () => void
}) {
  const [copied, setCopied] = useState(false)

  function copy() {
    navigator.clipboard.writeText(secret)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <div className="rounded-lg border border-success-border bg-success-soft p-4 space-y-3">
      <div className="flex items-start justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-success-fg-strong">{heading}</p>
          <p className="text-xs text-success-fg-strong mt-0.5">It will not be shown again.</p>
        </div>
        <button onClick={onDismiss} className="text-success-fg-strong hover:opacity-70 text-xs">
          Dismiss
        </button>
      </div>
      <div className="space-y-2">
        <div>
          <p className="text-xs text-success-fg-strong mb-1">Client ID</p>
          <code className="block rounded border border-success-border bg-card px-3 py-2 font-mono text-xs text-fg break-all">
            {clientID}
          </code>
        </div>
        <div>
          <p className="text-xs text-success-fg-strong mb-1">Client secret</p>
          <div className="flex items-center gap-2">
            <code className="flex-1 rounded border border-success-border bg-card px-3 py-2 font-mono text-xs text-fg break-all">
              {secret}
            </code>
            <Button size="sm" variant="outline" onClick={copy} className="shrink-0">
              <CopyIcon className="h-3.5 w-3.5 mr-1" />
              {copied ? 'Copied!' : 'Copy'}
            </Button>
          </div>
        </div>
      </div>
    </div>
  )
}

export function OAuthClientsPage() {
  const qc = useQueryClient()
  const [newName, setNewName] = useState('')
  const [newScopes, setNewScopes] = useState<string[]>([])
  const [createError, setCreateError] = useState('')
  const [created, setCreated] = useState<{ clientID: string; secret: string } | null>(null)
  const [rotated, setRotated] = useState<{ clientID: string; secret: string } | null>(null)
  const [pendingDelete, setPendingDelete] = useState<OAuthClient | null>(null)
  const [pendingRotate, setPendingRotate] = useState<OAuthClient | null>(null)

  const clientsQuery = useQuery({
    queryKey: ['admin', 'oauth-clients'],
    queryFn: listOAuthClients,
  })
  const { data: clients = [], isLoading } = clientsQuery
  // An audit entry's chip links here with the client's row in the address.
  const linked = useLinkedRow(!isLoading)

  // A client acts as a staff service user, so only the scopes a staff account can
  // use are offered; the server refuses any other at creation.
  const { data: catalogue = [] } = useQuery({
    queryKey: ['admin', 'scopes', 'staff'],
    queryFn: () => listScopes('staff'),
  })

  const createMutation = useMutation({
    mutationFn: () => createOAuthClient({ name: newName.trim(), scopes: newScopes }),
    onSuccess: (res) => {
      setNewName('')
      setNewScopes([])
      setCreateError('')
      setCreated({ clientID: res.client_id, secret: res.client_secret })
      create.done('Client created')
      qc.invalidateQueries({ queryKey: ['admin', 'oauth-clients'] })
    },
    onError: (err) => setCreateError(extractError(err)),
  })

  const create = useCreateDisclosure({
    addLabel: 'Add new OAuth client',
    discard: () => {
      setNewName('')
      setNewScopes([])
      setCreateError('')
    },
    isDirty: () => newName !== '' || newScopes.length > 0,
    busy: createMutation.isPending,
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteOAuthClient(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['admin', 'oauth-clients'] })
      setPendingDelete(null)
    },
  })

  const rotateMutation = useMutation({
    mutationFn: (id: string) => rotateOAuthClientSecret(id),
    onSuccess: (res) => {
      // One banner at a time: a secret still on screen from a creation is
      // replaced, never shown beside the new one.
      setCreated(null)
      setRotated({ clientID: res.client_id, secret: res.client_secret })
      setPendingRotate(null)
    },
  })

  function fmt(date?: string) {
    if (!date) return '—'
    return new Date(date).toLocaleDateString()
  }

  return (
    <Layout>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-2xl font-bold text-fg">OAuth Clients</h1>
            <p className="mt-1 text-sm text-fg-faint">
              Machine-to-machine integrations exchange a client ID and secret for a short-lived
              token. Each client acts as its own service user, and that user's groups are the
              client's ticket scope. Deleting a client stops its existing tokens working
              immediately and deletes its service user.
            </p>
          </div>
          <Button id={create.triggerId} className="shrink-0 pointer-coarse:min-h-11" {...create.buttonProps}>
            {!create.open && <PlusIcon className="mr-2 h-4 w-4" />}
            {create.label}
          </Button>
        </div>

        <CreateStatus message={create.status} />

        {rotated && (
          <SecretBanner
            clientID={rotated.clientID}
            secret={rotated.secret}
            heading="Secret rotated — copy the new secret now"
            onDismiss={() => setRotated(null)}
          />
        )}

        {created && (
          <div id={create.resultId} tabIndex={-1} className="focus:outline-none">
            <SecretBanner
              clientID={created.clientID}
              secret={created.secret}
              onDismiss={() => setCreated(null)}
            />
          </div>
        )}

        {create.open && (
        <div {...create.panelProps} className="rounded-lg border bg-card p-4">
          <p className="mb-3 text-sm font-medium text-fg-soft">Create new client</p>
          <div className="space-y-4">
            <Input
              placeholder="Client name (e.g. JIRA sync, CI pipeline)"
              value={newName}
              onChange={(e) => {
                setNewName(e.target.value)
                setCreateError('')
              }}
              maxLength={100}
              className="max-w-xs"
            />

            <ScopePicker
              catalogue={catalogue}
              selected={newScopes}
              onChange={setNewScopes}
              disabled={createMutation.isPending}
            />

            <div className="flex gap-2">
              <Button
                className="pointer-coarse:min-h-11"
                onClick={() => createMutation.mutate()}
                disabled={!newName.trim() || newScopes.length === 0 || createMutation.isPending}
              >
                <PlusIcon className="mr-2 h-4 w-4" />
                {createMutation.isPending ? 'Creating…' : 'Create'}
              </Button>
              <Button
                variant="outline"
                className="pointer-coarse:min-h-11"
                onClick={create.requestCancel}
                disabled={createMutation.isPending}
              >
                Cancel
              </Button>
            </div>
          </div>
          {createError && <p role="alert" className="mt-2 text-sm text-danger-fg">{createError}</p>}
        </div>
        )}

        <QueryError query={clientsQuery} what="OAuth clients" />
        {clientsQuery.isLoading ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : clientsQuery.data !== undefined && (
          <div className="rounded-lg border bg-card overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-subtle text-xs text-fg-faint uppercase">
                <tr>
                  <th className="px-4 py-3 text-left">Name</th>
                  <th className="px-4 py-3 text-left">Client ID</th>
                  <th className="px-4 py-3 text-left">Permissions</th>
                  <th className="px-4 py-3 text-left">Acts as</th>
                  <th className="px-4 py-3 text-left">Groups</th>
                  <th className="px-4 py-3 text-left">Created</th>
                  <th className="px-4 py-3 text-left">Last used</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {clients.map((c) => (
                  // id: the anchor an audit entry's credential chip links to; the hook
                  // finds it once the rows are here and marks it.
                  <tr
                    key={c.id} id={`client-${c.id}`}
                    data-linked={linked === `client-${c.id}` ? 'true' : undefined}
                    className="hover:bg-subtle data-[linked=true]:bg-info-soft"
                  >
                    <td className="px-4 py-3 font-medium text-fg">
                      <span className="flex items-center gap-2">
                        <PlugIcon className="h-3.5 w-3.5 text-fg-faint shrink-0" />
                        <span className="min-w-0 wrap-anywhere">{c.name}</span>
                      </span>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-fg-muted wrap-anywhere">{c.client_id}</td>
                    <td className="px-4 py-3">
                      {c.scopes?.length ? (
                        <div className="flex flex-wrap gap-1">
                          {c.scopes.map((sc) => (
                            <span
                              key={sc}
                              className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-fg-soft"
                            >
                              {sc}
                            </span>
                          ))}
                        </div>
                      ) : (
                        <span className="text-xs text-warning-fg">
                          None — this client is refused everywhere
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      {c.user_id ? (
                        <Link
                          to="/admin/users/$id"
                          params={{ id: c.user_id }}
                          className="text-link hover:underline wrap-anywhere"
                        >
                          {c.name} (service user)
                        </Link>
                      ) : (
                        <span className="text-fg-faint">—</span>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      {c.groups?.length ? (
                        <div className="flex flex-wrap gap-1">
                          {c.groups.map((g) => (
                            <span key={g.id} className="rounded bg-info-soft px-1.5 py-0.5 text-xs text-info-fg-strong wrap-anywhere">
                              {g.name}
                            </span>
                          ))}
                        </div>
                      ) : c.groups ? (
                        <span className="text-xs text-warning-fg">
                          No groups: with ticket scope on, this client sees no tickets
                        </span>
                      ) : (
                        <span className="text-fg-faint">—</span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-fg-faint">{fmt(c.created_at)}</td>
                    <td className="px-4 py-3 text-fg-faint">{c.last_used_at ? fmt(c.last_used_at) : 'Never used'}</td>
                    <td className="px-4 py-3 text-right whitespace-nowrap">
                      <Link
                        to="/admin/audit"
                        search={{ credential_id: c.id }}
                        className="mr-3 text-sm text-link hover:underline"
                      >
                        What this client did
                      </Link>
                      <Button
                        size="sm"
                        variant="outline"
                        className="mr-2"
                        onClick={() => setPendingRotate(c)}
                        disabled={rotateMutation.isPending}
                      >
                        Rotate secret
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        className="text-danger-fg border-danger-border hover:bg-danger-soft"
                        onClick={() => setPendingDelete(c)}
                        disabled={deleteMutation.isPending}
                      >
                        Revoke
                      </Button>
                    </td>
                  </tr>
                ))}
                {clients.length === 0 && (
                  <tr>
                    <td colSpan={8} className="px-4 py-8 text-center text-fg-faint">
                      <p>
                        No OAuth clients yet. A client lets an integration such as a CI pipeline or a sync job exchange its ID and secret for a token, with only the permissions you give it.
                      </p>
                      {!create.open && (
                        <Button className="mt-3 pointer-coarse:min-h-11" {...create.buttonProps}>
                          <PlusIcon className="mr-2 h-4 w-4" />
                          Add new OAuth client
                        </Button>
                      )}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <ConfirmDialog {...create.discardProps} />

      <ConfirmDialog
        open={pendingRotate !== null}
        onOpenChange={(open) => { if (!open) { setPendingRotate(null); rotateMutation.reset() } }}
        error={rotateMutation.isError ? extractError(rotateMutation.error) : undefined}
        title={`Rotate the secret of "${pendingRotate?.name ?? ''}"?`}
        description="The current secret stops working immediately, and so does every token issued with it. The integration stays broken until it is given the new secret, which is shown once."
        confirmLabel="Rotate"
        destructive={false}
        isPending={rotateMutation.isPending}
        onConfirm={() => { if (pendingRotate) rotateMutation.mutate(pendingRotate.id) }}
      />

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => { if (!open) { setPendingDelete(null); deleteMutation.reset() } }}
        error={deleteMutation.isError ? extractError(deleteMutation.error) : undefined}
        title={`Revoke client "${pendingDelete?.name ?? ''}"?`}
        description="Any integration using this client loses access immediately, including tokens it already holds. This cannot be undone."
        confirmLabel="Revoke"
        isPending={deleteMutation.isPending}
        onConfirm={() => { if (pendingDelete) deleteMutation.mutate(pendingDelete.id) }}
      />
    </Layout>
  )
}
