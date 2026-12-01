import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { disconnectUserConnection, disconnectUserConnections, listUserConnections } from '@/api/connections'
import { extractError } from '@/api/client'
import type { AdminConnectionView } from '@/api/types'
import { ConnectionRow } from '@/components/ConnectionRow'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Spinner } from '@/components/ui/spinner'

// Admin -> Users -> a person -> Connected apps (H6). The same list the person
// sees on their Account page, with each app's software id and version and a
// link to what the connection did, and Disconnect one / all.
//
// Both deletes are step-up and audited with the administrator as the actor. The
// API client's interceptor asks for the proof and sends the call again, so this
// card only has to show what is left when the proof does not come.

type Pending = { kind: 'one'; c: AdminConnectionView } | { kind: 'all' }

export function UserConnectionsCard({ userId, name }: { userId: string; name: string }) {
  const qc = useQueryClient()
  const key = ['admin', 'users', userId, 'connections']
  const list = useQuery({ queryKey: key, queryFn: () => listUserConnections(userId) })
  const [pending, setPending] = useState<Pending | null>(null)

  const done = () => {
    setPending(null)
    void qc.invalidateQueries({ queryKey: key })
  }
  const one = useMutation({ mutationFn: (grantId: string) => disconnectUserConnection(userId, grantId), onSuccess: done })
  const all = useMutation({ mutationFn: () => disconnectUserConnections(userId), onSuccess: done })
  const active = pending?.kind === 'all' ? all : one

  const rows = list.data ?? []
  const close = () => {
    setPending(null)
    one.reset()
    all.reset()
  }

  return (
    <div id="user-connected-apps" className="min-w-0 rounded-lg border bg-card">
      <div className="border-b px-5 py-3">
        <h2 className="text-sm font-semibold text-fg-soft">Connected apps</h2>
      </div>
      <div className="space-y-4 px-5 py-4">
        {list.isLoading && <Spinner />}
        {list.isError && <p role="alert" className="text-sm text-danger-fg">{extractError(list.error)}</p>}
        {list.isSuccess && rows.length === 0 && <p className="text-sm text-fg-muted">No apps are connected.</p>}
        {rows.length > 0 && (
          <>
            <ul className="divide-y">
              {rows.map((c) => (
                <ConnectionRow
                  key={c.id}
                  c={c}
                  onDisconnect={() => setPending({ kind: 'one', c })}
                  extra={
                    <>
                      {(c.software_id || c.software_version) && (
                        <p className="mt-0.5 text-xs text-fg-faint wrap-anywhere">
                          Software {c.software_id ? <bdi>{c.software_id}</bdi> : 'not named'}
                          {c.software_version && <> version <bdi>{c.software_version}</bdi></>}
                        </p>
                      )}
                      <p className="mt-1 text-xs">
                        <Link to="/admin/audit" search={{ credential_id: c.id }} className="text-link hover:underline">
                          Show what this connection did
                        </Link>
                      </p>
                    </>
                  }
                />
              ))}
            </ul>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
              onClick={() => setPending({ kind: 'all' })}
            >
              Disconnect all apps
            </Button>
          </>
        )}
        <p className="text-xs text-fg-faint">
          Disabling, deleting or changing the role of an account, and resetting its password or second factor, disconnect
          every app by themselves.
        </p>
      </div>

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => { if (!open && !active.isPending) close() }}
        title={pending?.kind === 'all' ? 'Disconnect all apps?' : `Disconnect ${(pending?.kind === 'one' && pending.c.client_name.trim()) || 'this app'}?`}
        description={
          pending?.kind === 'all'
            ? `This ends all ${rows.length} ${rows.length === 1 ? 'app' : 'apps'} of ${name} at once. Each stops working immediately. It is recorded in the audit log with you as the actor.`
            : `It stops working for ${name} immediately. It is recorded in the audit log with you as the actor.`
        }
        confirmLabel={pending?.kind === 'all' ? 'Disconnect all' : 'Disconnect'}
        isPending={active.isPending}
        error={active.isError ? extractError(active.error) : undefined}
        onConfirm={() => {
          if (pending?.kind === 'all') all.mutate()
          else if (pending?.kind === 'one') one.mutate(pending.c.id)
        }}
      />
    </div>
  )
}
