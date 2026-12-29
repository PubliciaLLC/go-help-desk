import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { addTicketCCs, listTicketCCs, removeTicketCC } from '@/api/tickets'
import { extractError } from '@/api/client'
import type { CopyAccess, CopyRecipient } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CanReplyBox } from './CanReplyBox'

// WP-22: the Copied on card (design §2.7a). Three views, picked by the page from
// who is looking:
//   - staff: every row, with the account's state and the tier it gives on this
//     ticket, the flags, the add form with the "Can reply" box, and remove on any row;
//   - requester: every address, removable for the rows the requester added, and
//     the add form without the box (the server refuses the box from a requester);
//   - copy: the viewer's own row only, a notice that they were copied, and
//     "Remove me".
// The server shapes the answer; this card only shows what it was given.

export type CopiedOnView = 'staff' | 'requester' | 'copy'

const ACCESS_LABEL: Record<CopyAccess, string> = {
  reply: 'Can reply',
  read: 'Read only',
  reply_notes: 'Can reply, reads internal notes',
}

const STATE_LABEL: Record<string, string> = {
  deleted: 'Deleted account',
  disabled: 'Disabled account',
}

// canAdd is false while copy recipients are switched off: the list still shows
// (staff may clear it) but the add form does not, because the server would refuse it.
export function CopiedOnCard({ ticketId, view, canAdd = true }: { ticketId: string; view: CopiedOnView; canAdd?: boolean }) {
  const qc = useQueryClient()
  const key = ['ccs', ticketId]
  const [email, setEmail] = useState('')
  const [canReply, setCanReply] = useState(false)
  const [error, setError] = useState('')
  // What a successful add or remove said, for the live region. Read by screen
  // readers without moving focus.
  const [notice, setNotice] = useState('')
  const errorId = useId()

  const { data: rows = [], isLoading, isError } = useQuery({
    queryKey: key,
    queryFn: () => listTicketCCs(ticketId),
  })

  const refresh = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: key }),
      qc.invalidateQueries({ queryKey: ['ticketAudit', ticketId] }),
    ])

  const add = useMutation({
    // Only staff choose the box: a requester's add sends no can_reply at all.
    mutationFn: (address: string) =>
      addTicketCCs(ticketId, [address], view === 'staff' ? canReply : undefined),
    onMutate: () => {
      setError('')
      setNotice('')
    },
    onSuccess: (_data, address) => {
      setEmail('')
      setCanReply(false)
      setNotice(`Added ${address}`)
    },
    onError: (err) => setError(extractError(err)),
    onSettled: refresh,
  })

  const remove = useMutation({
    mutationFn: (row: { id: string; email: string }) => removeTicketCC(ticketId, row.id),
    onMutate: () => {
      setError('')
      setNotice('')
    },
    onSuccess: (_data, row) => setNotice(`Removed ${row.email}`),
    onError: (err) => setError(extractError(err)),
    onSettled: refresh,
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const address = email.trim()
    if (address === '') return
    add.mutate(address)
  }

  if (view === 'copy') {
    const self = rows.find((r) => r.self)
    return (
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
            Copied on this ticket
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          <p className="text-fg-soft">You were copied on this ticket</p>
          {self && <AccessLine access={self.access} />}
          {self && (
            <Button
              variant="outline"
              size="sm"
              disabled={remove.isPending}
              onClick={() => remove.mutate({ id: self.id, email: self.email })}
            >
              Remove me
            </Button>
          )}
          <p role="status" className="sr-only">{notice}</p>
          {error && <p id={errorId} role="alert" className="text-danger-fg">{error}</p>}
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
          Copied on
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {isLoading && <p className="text-fg-soft">Loading…</p>}
        {isError && <p role="alert" className="text-danger-fg">Could not load who is copied.</p>}
        {!isLoading && !isError && rows.length === 0 && (
          <p className="text-fg-soft">No one is copied on this ticket.</p>
        )}
        {rows.length > 0 && (
          <ul className="space-y-2">
            {rows.map((r) => (
              <CopyRow
                key={r.id}
                row={r}
                view={view}
                pending={remove.isPending}
                onRemove={() => remove.mutate({ id: r.id, email: r.email })}
              />
            ))}
          </ul>
        )}

        <p role="status" className="sr-only">{notice}</p>

        {canAdd && (
          <form onSubmit={submit} className="space-y-2">
            <label className="block">
              <span className="mb-1 block text-xs text-fg-soft">Add an email address</span>
              <Input
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                autoComplete="off"
                aria-describedby={error ? errorId : undefined}
              />
            </label>
            {view === 'staff' && <CanReplyBox checked={canReply} onChange={setCanReply} />}
            <Button type="submit" size="sm" disabled={add.isPending || email.trim() === ''}>
              Add
            </Button>
            {error && <p id={errorId} role="alert" className="text-danger-fg">{error}</p>}
          </form>
        )}
        {!canAdd && error && <p id={errorId} role="alert" className="text-danger-fg">{error}</p>}
      </CardContent>
    </Card>
  )
}

function CopyRow({
  row,
  view,
  pending,
  onRemove,
}: {
  row: CopyRecipient
  view: CopiedOnView
  pending: boolean
  onRemove: () => void
}) {
  const state = view === 'staff' && row.account ? STATE_LABEL[row.account.state] : undefined
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium text-fg wrap-anywhere">{row.email}</span>
        {view === 'staff' && row.account && (
          <span className="text-xs text-fg-soft wrap-anywhere">{row.account.display_name}</span>
        )}
        {state && <span className="text-xs text-fg-soft">{state}</span>}
        {view === 'staff' && (
          <Button variant="ghost" size="sm" disabled={pending} onClick={onRemove} aria-label={`Remove ${row.email}`}>
            Remove
          </Button>
        )}
        {view === 'requester' && row.removable && (
          <Button variant="ghost" size="sm" disabled={pending} onClick={onRemove} aria-label={`Remove ${row.email}`}>
            Remove
          </Button>
        )}
      </div>
      {view === 'staff' && (
        <p className="flex flex-wrap gap-x-2 text-xs text-fg-soft">
          <span>{row.access ? ACCESS_LABEL[row.access] : 'No access'}</span>
          {row.added_by && (
            <span>added by {row.added_by === 'staff' ? 'staff' : 'the requester'}</span>
          )}
        </p>
      )}
    </li>
  )
}

function AccessLine({ access }: { access?: CopyAccess }) {
  return <p className="text-xs text-fg-soft">{access ? ACCESS_LABEL[access] : ''}</p>
}
