import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { changeRequester, type RequesterChange } from '@/api/tickets'
import { getSiteConfig } from '@/api/admin'
import { apiRefusal, extractError } from '@/api/client'
import type { Ticket } from '@/api/types'
import { useAuthStore } from '@/store/auth'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { TOUCH_SIZE } from '@/components/admin/touchTargets'
import { RequesterPicker } from './RequesterPicker'
import { requesterChangeBody, type Requester } from './requester'

// #857: staff and administrators change who a ticket is for, from the
// Requester line on the ticket page. The dialog is the confirmation. Nobody is
// emailed unless the box is ticked (#1124), and when the box cannot be offered
// the notice says how to tell the new requester (a public reply with Notify
// customer on). The server decides again on every request: a refusal stays in
// the dialog, which does not close.

const START: Requester = { mode: 'user', picked: null }

// What the dialog knew about the new requester before the server answered.
function nameOf(value: Requester, meName: string | undefined): string {
  if (value.mode === 'me') return meName ?? ''
  if (value.mode === 'user') return value.picked?.display_name ?? ''
  return value.name.trim()
}

interface Pending {
  body: RequesterChange
  // The name the dialog had, for the announcement if the page does not have one.
  name: string
  // The ticket this change was made on.
  ticketId: string
  // The ticket as the cache held it before the change, to tell a no-op from a change.
  before: Pick<Ticket, 'reporter_user_id' | 'guest_email' | 'updated_at'> | undefined
}

// The server sets updated_at only when it writes, and staff receive it, so the
// two answers differ exactly when the change was made. Without updated_at (an
// answer that does not carry it) the ids and the address are compared instead.
// A missing cache entry proves nothing, so it is never a no-op.
function unchangedBy(before: Pending['before'], answer: Ticket): boolean {
  if (!before) return false
  if (answer.updated_at !== undefined && before.updated_at !== undefined) {
    return answer.updated_at === before.updated_at
  }
  return before.reporter_user_id === answer.reporter_user_id && before.guest_email === answer.guest_email
}

interface ChangeRequesterControlProps {
  ticketId: string
  // The change went through, and the ticket can no longer be read by this
  // person (a scoped staff member who was the requester). The page says so.
  onMovedAway?: () => void
}

export function ChangeRequesterControl({ ticketId, onMovedAway }: ChangeRequesterControlProps) {
  const me = useAuthStore((s) => s.user)
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [value, setValue] = useState<Requester>(START)
  const [notify, setNotify] = useState(false)
  const [error, setError] = useState('')
  const { data: site } = useQuery({ queryKey: ['site-config'], queryFn: getSiteConfig, retry: false })
  // A guest's link works only while guest submission is on.
  const canNotify = site?.email_enabled === true && (value.mode !== 'email' || site.guest_submission_enabled === true)
  // Read by a screen reader once the change has gone through. The region is
  // always in the page, as FollowersPanel's is: one that appears with its text
  // is often not announced.
  const [announcement, setAnnouncement] = useState('')
  // Radix returns focus only to a Dialog.Trigger, and this dialog has none, so
  // focus goes back to the Change button by hand (on every way of closing).
  const trigger = useRef<HTMLButtonElement>(null)
  // The ticket the page shows now. The page can move to another ticket while a
  // refetch is in flight (browser Back), and that result is not this page's.
  const shown = useRef(ticketId)
  useEffect(() => {
    shown.current = ticketId
  }, [ticketId])

  // Runs after the dialog has closed, without the mutation waiting on it: the
  // refetch can take a while, and the button must not say "Working…" meanwhile.
  async function settle(answer: Ticket, p: Pending) {
    await Promise.all([
      qc.invalidateQueries({ queryKey: ['ticket', p.ticketId] }),
      qc.invalidateQueries({ queryKey: ['ticketAudit', p.ticketId] }),
      qc.invalidateQueries({ queryKey: ['tickets'] }),
      qc.invalidateQueries({ queryKey: ['ccs', p.ticketId] }),
    ])
    if (shown.current !== p.ticketId) return
    const state = qc.getQueryState(['ticket', p.ticketId])
    if (state?.status === 'error' && apiRefusal(state.error).status === 404) {
      onMovedAway?.()
      return
    }
    if (unchangedBy(p.before, answer)) {
      setAnnouncement('Requester unchanged.')
      return
    }
    // The page's ticket, read again, names the requester the way the page shows
    // it; the dialog's own name is the fallback.
    const fresh = qc.getQueryData<Ticket>(['ticket', p.ticketId])?.requester?.name
    const name = fresh || p.name
    setAnnouncement(name ? `Requester changed to ${name}.` : 'Requester changed.')
  }

  const change = useMutation({
    mutationFn: (p: Pending) => changeRequester(ticketId, p.body),
    onMutate: () => setError(''),
    onSuccess: (answer, p) => {
      setOpen(false)
      setValue(START)
      setNotify(false)
      setAnnouncement('')
      void settle(answer, p)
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
      setNotify(false)
    }
  }

  function confirm() {
    const r = requesterChangeBody(value, me?.id ?? '')
    if ('error' in r) {
      setError(r.error)
      return
    }
    const before = qc.getQueryData<Ticket>(['ticket', ticketId])
    change.mutate({
      body: canNotify && notify ? { ...r.body, notify_new_requester: true } : r.body,
      name: nameOf(value, me?.display_name),
      ticketId,
      before: before && {
        reporter_user_id: before.reporter_user_id,
        guest_email: before.guest_email,
        updated_at: before.updated_at,
      },
    })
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
            <RequesterPicker
              value={value}
              onChange={(r) => {
                setValue(r)
                setError('')
              }}
              disabled={change.isPending}
              purpose="change"
            />
            {canNotify && (
              <label className="flex min-h-6 items-center gap-2 py-1 text-sm">
                <input
                  type="checkbox"
                  checked={notify}
                  onChange={(e) => setNotify(e.target.checked)}
                  className="h-4 w-4 rounded border-border-strong"
                  disabled={change.isPending}
                />
                Notify the new requester
              </label>
            )}
            {canNotify ? (
              <p>
                The new requester is emailed only if you tick the box. The current requester loses access
                to this ticket. The new requester sees all of it, including earlier replies.
              </p>
            ) : (
              <p>
                Nobody is emailed. The current requester loses access to this ticket. The new requester
                sees all of it, including earlier replies. To tell them, post a public reply with Notify
                customer on.
              </p>
            )}
          </div>
        }
      />
    </span>
  )
}
