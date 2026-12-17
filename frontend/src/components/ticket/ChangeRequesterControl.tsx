import { useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { changeRequester } from '@/api/tickets'
import type { Ticket } from '@/api/types'
import { extractError } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { TOUCH_SIZE } from '@/components/admin/touchTargets'
import { RequesterPicker } from './RequesterPicker'
import { requesterChangeBody, type Requester } from './requester'

// #857: staff and administrators change who a ticket is for, from the
// Requester line on the ticket page. The dialog is the confirmation. Nobody is
// emailed, so the notice says how to tell the new requester (a public reply
// with Notify customer on). The server decides again on every request: a
// refusal stays in the dialog, which does not close.

const START: Requester = { mode: 'user', picked: null }

// The name the new requester is announced by: the server's answer, else what
// the dialog had.
function nameOf(value: Requester): string {
  if (value.mode === 'user') return value.picked?.display_name ?? ''
  if (value.mode === 'email') return value.name.trim()
  return ''
}

export function ChangeRequesterControl({ ticketId }: { ticketId: string }) {
  const me = useAuthStore((s) => s.user)
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  // Radix returns focus only to a Dialog.Trigger, and this dialog has none, so
  // focus goes back to the Change button by hand (on every way of closing).
  const trigger = useRef<HTMLButtonElement>(null)
  const [value, setValue] = useState<Requester>(START)
  const [error, setError] = useState('')
  // Read by a screen reader once the change has gone through. The region is
  // always in the page, as FollowersPanel's is: one that appears with its text
  // is often not announced.
  const [announcement, setAnnouncement] = useState('')

  const change = useMutation({
    mutationFn: (v: { body: Parameters<typeof changeRequester>[1]; name: string }) => changeRequester(ticketId, v.body),
    onMutate: () => setError(''),
    onSuccess: async (ticket: Ticket, v) => {
      setOpen(false)
      setValue(START)
      setAnnouncement(`Requester changed to ${ticket.requester?.name || v.name || 'the new requester'}.`)
      // The page's ticket, audit feed, list and copy list all read the change.
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['ticket', ticketId] }),
        qc.invalidateQueries({ queryKey: ['ticketAudit', ticketId] }),
        qc.invalidateQueries({ queryKey: ['tickets'] }),
        qc.invalidateQueries({ queryKey: ['ccs', ticketId] }),
      ])
    },
    onError: (err) => {
      setError(extractError(err))
    },
  })

  function close(next: boolean) {
    if (change.isPending) return
    setOpen(next)
    if (!next) {
      setError('')
      setValue(START)
    }
  }

  function confirm() {
    const r = requesterChangeBody(value, me?.id ?? '')
    if ('error' in r) {
      setError(r.error)
      return
    }
    setAnnouncement('')
    change.mutate({ body: r.body, name: nameOf(value) })
  }

  return (
    <span className="ml-2 inline-flex items-center align-middle">
      <Button
        ref={trigger}
        variant="outline"
        size="sm"
        aria-label="Change requester"
        className={`h-7 text-xs ${TOUCH_SIZE}`}
        onClick={() => setOpen(true)}
      >
        Change
      </Button>
      <span role="status" aria-live="polite" className="sr-only">{announcement}</span>
      <ConfirmDialog
        open={open}
        onOpenChange={close}
        title="Change requester"
        confirmLabel="Change requester"
        destructive={false}
        isPending={change.isPending}
        error={error}
        onConfirm={confirm}
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          trigger.current?.focus()
        }}
        description={
          <div className="space-y-4">
            <p>Choose who this ticket is for now.</p>
            <RequesterPicker value={value} onChange={setValue} disabled={change.isPending} purpose="change" />
            <p>
              Nobody is emailed. The current requester loses access to this ticket. The new requester
              sees all of it, including earlier replies. To tell them, post a public reply with Notify
              customer on.
            </p>
          </div>
        }
      />
    </span>
  )
}
