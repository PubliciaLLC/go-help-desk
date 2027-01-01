import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { disconnectAllConnections, disconnectAppEverywhere, listAllConnections } from '@/api/connections'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Spinner } from '@/components/ui/spinner'
import { Section } from '@/pages/admin/settings/primitives'
import { ORG_CONNECTIONS_KEY, accessWords, groupByApp, lastUsedWords, returnsWords, type AppGroup } from '@/lib/connections'

// Authentication -> Connected apps across the help desk: every connection,
// grouped by app, with "Disconnect everyone from this app".
//
// This is how an administrator stops a malicious app that calls itself "Claude":
// the allow-list then stops it coming back. It does not depend on the switch:
// ending access is never switched off.
//
// "Disconnect everyone from this app" is built from the app's id and from
// nothing else. The server reads a missing or empty client as every app, so a
// group the server sent without an id has no button at all (and the API client
// refuses to send one regardless: api/connections.ts).

const PAGE = 200

export function ConnectedAppsOrgSection() {
  const qc = useQueryClient()
  const list = useInfiniteQuery({
    queryKey: [...ORG_CONNECTIONS_KEY, 'list'],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => listAllConnections({ limit: PAGE, offset: pageParam }),
    getNextPageParam: (last, pages) => {
      const loaded = pages.reduce((n, p) => n + p.items.length, 0)
      return last.items.length > 0 && loaded < last.total ? loaded : undefined
    },
  })
  const [pending, setPending] = useState<AppGroup | null>(null)
  const [confirmAll, setConfirmAll] = useState(false)

  const rows = useMemo(() => list.data?.pages.flatMap((p) => p.items) ?? [], [list.data])
  const groups = useMemo(() => groupByApp(rows), [rows])
  const total = list.data?.pages.at(-1)?.total ?? 0

  const end = useMutation({
    // The id is read from the group at the moment of the call. A group with no id
    // never gets here (no button), and disconnectAppEverywhere refuses one anyway.
    mutationFn: (g: AppGroup) => disconnectAppEverywhere(g.appId as string),
    onSuccess: () => {
      setPending(null)
      void qc.invalidateQueries({ queryKey: ORG_CONNECTIONS_KEY })
    },
  })

  const endAll = useMutation({
    mutationFn: () => disconnectAllConnections(),
    onSuccess: () => {
      setConfirmAll(false)
      void qc.invalidateQueries({ queryKey: ORG_CONNECTIONS_KEY })
    },
  })

  return (
    <Section title="Connected apps across the help desk">
      <div className="space-y-3 px-5 py-4">
        <p className="text-sm text-fg-faint">
          Every connection people have made, by app. To stop an app that is not what it says it is, disconnect everyone
          from it here, then <Link to="/admin/settings/authentication/mcp" className="underline">limit where apps may return to</Link> on the AI / MCP tab so that it cannot come back.
        </p>
        {list.isLoading && <Spinner />}
        {list.isError && <p role="alert" className="text-sm text-danger-fg">{extractError(list.error)}</p>}
        {list.isSuccess && groups.length === 0 && <p className="text-sm text-fg-muted">No apps are connected.</p>}

        {total > 0 && (
          <div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
              onClick={() => setConfirmAll(true)}
            >
              Disconnect all connections
            </Button>
          </div>
        )}

        {groups.length > 0 && (
          <ul className="divide-y rounded-md border">
            {groups.map((g) => (
              <li key={g.appId ?? `row:${g.rows[0].id}`} className="space-y-2 px-3 py-3">
                <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
                  <div className="min-w-0 flex-1 basis-56">
                    <p className="text-sm font-medium text-fg wrap-anywhere">
                      {g.name.trim() !== '' ? <bdi>{g.name}</bdi> : 'An app that did not give a name'}
                    </p>
                    <p className="text-xs text-fg-muted wrap-anywhere">
                      Returns to <bdi>{returnsWords(g.redirect)}</bdi> · {g.rows.length}{' '}
                      {g.rows.length === 1 ? 'connection' : 'connections'} · last used {lastUsedWords(g.lastUsed)}
                    </p>
                  </div>
                  {g.appId !== null ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="border-danger-border text-danger-fg hover:bg-danger-soft hover:text-danger-fg-strong"
                      aria-label={`Disconnect everyone from ${g.name.trim() || 'this app'}`}
                      onClick={() => setPending(g)}
                    >
                      Disconnect everyone from this app
                    </Button>
                  ) : (
                    <p className="text-xs text-fg-faint">
                      The server sent no id for this app, so it cannot be disconnected as a whole. End its connections
                      from each person&apos;s page.
                    </p>
                  )}
                </div>
                <details>
                  <summary className="cursor-pointer text-xs text-fg-muted">Who holds them</summary>
                  <ul className="mt-2 space-y-2">
                    {g.rows.map((c) => (
                      <li key={c.id} className="text-xs text-fg-muted wrap-anywhere">
                        {c.owner ? (
                          <>
                            <Link to="/admin/users/$id" params={{ id: c.owner.id }} className="font-medium text-link hover:underline">
                              <bdi>{c.owner.display_name}</bdi>
                            </Link>{' '}
                            (<bdi>{c.owner.email}</bdi>, {c.owner.role})
                          </>
                        ) : (
                          'Someone'
                        )}
                        {' · '}
                        {accessWords(c.scopes)} · connected {new Date(c.created_at).toLocaleDateString()} · last used{' '}
                        {lastUsedWords(c.last_used_at)} · expires {new Date(c.expires_at).toLocaleDateString()}
                      </li>
                    ))}
                  </ul>
                </details>
              </li>
            ))}
          </ul>
        )}

        {list.hasNextPage && (
          <div className="flex flex-wrap items-center gap-3">
            <p className="text-xs text-fg-faint">
              Showing {rows.length} of {total} connections. The counts above cover those.
            </p>
            <Button type="button" size="sm" variant="outline" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
              Show more
            </Button>
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => { if (!open && !end.isPending) { setPending(null); end.reset() } }}
        title={`Disconnect everyone from ${pending?.name.trim() || 'this app'}?`}
        description={
          pending
            ? `This ends ${list.hasNextPage ? 'at least ' : ''}${pending.rows.length} ${pending.rows.length === 1 ? 'connection' : 'connections'} to it, of everyone who holds one, right away. Each person has to approve it again to reconnect it, so limit where apps may return to if it should not come back. Each is recorded in the audit log with you as the actor.`
            : undefined
        }
        confirmLabel="Disconnect everyone"
        isPending={end.isPending}
        error={end.isError ? extractError(end.error) : undefined}
        onConfirm={() => { if (pending) end.mutate(pending) }}
      />

      <ConfirmDialog
        open={confirmAll}
        onOpenChange={(open) => { if (!open && !endAll.isPending) { setConfirmAll(false); endAll.reset() } }}
        title="Disconnect all connections?"
        description={`This ends all ${total} ${total === 1 ? 'connection' : 'connections'} of every app and every person, right away. Each person has to approve each app again to reconnect it. It is recorded in the audit log as one entry, with the count and you as the actor.`}
        confirmLabel="Disconnect all"
        isPending={endAll.isPending}
        error={endAll.isError ? extractError(endAll.error) : undefined}
        onConfirm={() => endAll.mutate()}
      />
    </Section>
  )
}
