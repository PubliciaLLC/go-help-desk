import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CopyIcon, PlugZapIcon } from 'lucide-react'
import { disconnectMyConnection, disconnectMyConnections } from '@/api/connections'
import { extractError } from '@/api/client'
import type { ConnectionView } from '@/api/types'
import { ConnectionRow } from '@/components/ConnectionRow'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Spinner } from '@/components/ui/spinner'
import { MY_CONNECTIONS_KEY, useMyConnections } from '@/lib/useMyConnections'

// Account -> Connected apps (H6): the AI assistants this person has allowed to
// act as them.
//
// It is shown while connecting is switched on, and also while the person still
// holds a connection after it was switched off: ending access is never
// switched off, so the list and Disconnect do not depend on the switch. The
// address to give an assistant is offered only while it is on.
//
// Everything an app told the help desk (its name, its host) is shown as text.

type Pending = { kind: 'one'; c: ConnectionView } | { kind: 'all' }

function Address({ url }: { url: string }) {
  const [copy, setCopy] = useState<'idle' | 'ok' | 'failed'>('idle')
  async function run() {
    try {
      // No clipboard (an insecure page, an old browser) is a failure, said out loud.
      if (!navigator.clipboard) throw new Error('no clipboard')
      await navigator.clipboard.writeText(url)
      setCopy('ok')
    } catch {
      setCopy('failed')
    }
  }
  return (
    <div className="space-y-2">
      <p className="text-sm text-fg-soft">Add this address in your AI assistant.</p>
      <div className="flex flex-wrap items-center gap-2">
        <code className="min-w-0 flex-1 basis-56 rounded border bg-subtle px-3 py-2 font-mono text-xs text-fg break-all">{url}</code>
        <Button type="button" size="sm" variant="outline" onClick={() => void run()}>
          <CopyIcon className="mr-1 h-3.5 w-3.5" aria-hidden="true" />
          Copy address
        </Button>
      </div>
      <p role="status" className="text-xs text-fg-faint">
        {copy === 'ok' && 'Copied'}
        {copy === 'failed' && 'Select the address and copy it by hand.'}
      </p>
    </div>
  )
}

export function ConnectedAppsSection() {
  const qc = useQueryClient()
  const { query, list, enabled, mcpUrl, involved } = useMyConnections()
  const [pending, setPending] = useState<Pending | null>(null)

  const done = () => {
    setPending(null)
    void qc.invalidateQueries({ queryKey: MY_CONNECTIONS_KEY })
  }
  const one = useMutation({ mutationFn: (id: string) => disconnectMyConnection(id), onSuccess: done })
  const all = useMutation({ mutationFn: () => disconnectMyConnections(), onSuccess: done })
  const active = pending?.kind === 'all' ? all : one

  if (!involved) return null

  const close = () => {
    setPending(null)
    one.reset()
    all.reset()
  }

  return (
    <section id="connected-apps" className="rounded-lg border bg-card">
      <div className="flex items-start gap-3 border-b p-4">
        <div className="mt-0.5 text-fg-faint"><PlugZapIcon className="h-4 w-4" /></div>
        <div className="min-w-0">
          <h2 className="text-sm font-semibold text-fg">Connected apps</h2>
          <p className="mt-0.5 text-xs text-fg-faint">
            AI assistants you have allowed to use this help desk as you, with your access and no more.
          </p>
        </div>
      </div>
      <div className="space-y-4 p-4">
        {query.isLoading && <Spinner />}
        {query.isError && (
          <p role="alert" className="text-sm text-danger-fg">{extractError(query.error)}</p>
        )}

        {query.isSuccess && list.length === 0 && enabled && (
          <p className="text-sm text-fg-muted">No apps are connected.</p>
        )}
        {list.length > 0 && (
          <>
            {!enabled && (
              <p className="text-sm text-fg-muted">
                Connecting apps is switched off on this help desk, so the apps below do not work now. They are kept, and
                would work again if it were switched back on. Disconnect any you no longer want.
              </p>
            )}
            <ul className="divide-y">
              {list.map((c) => (
                <ConnectionRow key={c.id} c={c} onDisconnect={() => setPending({ kind: 'one', c })} />
              ))}
            </ul>
            <Button type="button" variant="outline" className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong" onClick={() => setPending({ kind: 'all' })}>
              Disconnect all apps
            </Button>
          </>
        )}

        {enabled && mcpUrl && <Address url={mcpUrl} />}
        {enabled && (
          <p className="text-sm text-fg-muted">
            Never paste a token, a password, a cookie or any other secret into a chat or a tool. An app signs in by
            itself: you approve it in this browser, and you can end it here.
          </p>
        )}
      </div>

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => { if (!open && !active.isPending) close() }}
        title={pending?.kind === 'all' ? 'Disconnect all apps?' : `Disconnect ${(pending?.kind === 'one' && pending.c.client_name.trim()) || 'this app'}?`}
        description={
          pending?.kind === 'all'
            ? `This ends all ${list.length} ${list.length === 1 ? 'app' : 'apps'} at once. Each one stops working immediately and has to ask you again to reconnect.`
            : 'It stops working immediately and has to ask you again to reconnect.'
        }
        confirmLabel={pending?.kind === 'all' ? 'Disconnect all' : 'Disconnect'}
        isPending={active.isPending}
        error={active.isError ? extractError(active.error) : undefined}
        onConfirm={() => {
          if (pending?.kind === 'all') all.mutate()
          else if (pending?.kind === 'one') one.mutate(pending.c.id)
        }}
      />
    </section>
  )
}
