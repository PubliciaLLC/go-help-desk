import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import axios from 'axios'

import { getMe } from '@/api/auth'
import { getSiteConfig } from '@/api/admin'
import { redeemCCLink } from '@/api/client'
import {
  addGuestReply,
  createGuestFollowUp,
  getGuestTicket,
  GuestFollowUpRateLimited,
  GuestLinkInvalid,
  listGuestCCs,
  removeGuestCC,
  uploadGuestAttachment,
} from '@/api/guest'
import { forgetCCLink, keepCCLink, peekCCLink } from '@/lib/ccLink'
import { openMfaCleanup } from '@/lib/mfaCleanup'
import { rememberReturnTo } from '@/lib/returnTo'
import { AttachmentUpload, type UploadState } from '@/components/AttachmentUpload'
import { uploadKey } from '@/lib/uploadKey'
import { Button } from '@/components/ui/button'
import { GuestCopies } from '@/components/ticket/GuestCopies'
import { TextLimit } from '@/components/TextLimit'
import { isOverLimit } from '@/lib/textLimit'
import { guestReplyLabel } from '@/lib/guestReplyLabel'
import { MarkdownEditor } from '@/components/editor/MarkdownEditor'
import { TicketText } from '@/components/TicketText'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

// The ticket a guest reached by link.
//
// The token arrives in the URL FRAGMENT, which browsers never send to a
// server. It was briefly a path segment, and that put it in this application's
// own request log at INFO on the first load of the shell — before any proxy or
// CDN in front of us got a turn. A fragment cannot be logged by any of them,
// and is not sent in Referer either.
//
// Read once on mount, then cleared from the address bar and from history, so
// it does not survive a screenshot or a shared URL. It lives in component
// state from then on and goes back as an Authorization header.
export function GuestTicketViewPage() {
  const qc = useQueryClient()
  const [reply, setReply] = useState('')
  const [removed, setRemoved] = useState(false)
  const [confirmRemove, setConfirmRemove] = useState(false)

  // useMemo, not useState+useEffect: the value has to exist for the first
  // render's query, and the effect below wipes the source it is read from.
  const token = useMemo(() => window.location.hash.replace(/^#/, ''), [])

  useEffect(() => {
    // replaceState, not pushState: the token must not survive in history
    // either, and the back button should leave the page rather than return to
    // a URL that still carries it.
    window.history.replaceState(null, '', '/g')
  }, [])

  const { data: ticket, isLoading, error, refetch } = useQuery({
    queryKey: ['guest-ticket', token],
    queryFn: () => getGuestTicket(token),
    retry: false,
    // No token, no request. A bare /g with nothing after the hash is someone
    // who lost the fragment, and the error branch below is the right answer.
    enabled: token !== '',
  })

  // A copy's own link (WP-24). The list answers with `self` on the copy this
  // link belongs to; a guest's own link has no `self`, and a failed lookup
  // (copies off, or not a copy) leaves the copy notice out.
  const { data: copies, isPending: copiesPending } = useQuery({
    queryKey: ['guest-ccs', token],
    queryFn: () => listGuestCCs(token),
    retry: false,
    enabled: token !== '' && !!ticket,
  })
  const self = copies?.ccs.find((c) => c.self)
  // A read-only copy (tier 3) reads the conversation and nothing else: no
  // reply box and no attachment. The server refuses both anyway.
  const readOnlyCopy = self?.access === 'read'

  const removeMe = useMutation({
    mutationFn: () => removeGuestCC(token, self!.id),
    onSuccess: () => setRemoved(true),
  })

  // Whether this instance lets this link attach, and the per-file limit that
  // applies. A copy's link (self is its row) follows ticket_cc_attachments_enabled
  // (S8); the guest's own link follows guest_attachments_enabled (#445). Until the
  // copy list has answered, self is not known, so neither switch is taken to apply
  // and no control shows (R-nit 9). A failed or slow lookup leaves the control
  // hidden: offering a button that can only fail is worse than not offering one.
  const { data: site } = useQuery({ queryKey: ['site-config'], queryFn: getSiteConfig, retry: false })
  const uploadsOn =
    !copiesPending && (self ? site?.ticket_cc_attachments_enabled === true : site?.guest_attachments_enabled === true)
  const canAttach = uploadsOn && typeof site?.guest_attachment_max_bytes === 'number'

  // Two limits, and the page offers only what both allow at once: the ticket's
  // cap, less what this visit has attached, and the hour's uploads. Offering
  // five when the hour allows three would hand the guest two refusals.
  const perTicket = site?.guest_attachment_max_per_ticket ?? 5
  const perHour = site?.guest_attachment_uploads_per_hour ?? perTicket

  const [uploadStates, setUploadStates] = useState<Record<string, UploadState> | undefined>()
  const [uploading, setUploading] = useState<File[]>([])
  const [attached, setAttached] = useState<string[]>([])
  const [uploadErrors, setUploadErrors] = useState<string[]>([])

  // Each chosen file is sent as soon as it is chosen, one after another. There
  // is no draft to submit: a guest attachment belongs to the ticket, not to a
  // reply. The server's reason is shown for a refusal, never the file's content.
  async function sendFiles(files: File[]) {
    if (files.length === 0) return
    setUploading(files)
    setUploadErrors([])
    setUploadStates(Object.fromEntries(files.map((f, i) => [uploadKey(f, i), { status: 'pending' as const }])))
    for (const [i, f] of files.entries()) {
      setUploadStates((s) => ({ ...s, [uploadKey(f, i)]: { status: 'uploading' } }))
      try {
        await uploadGuestAttachment(token, f)
        setAttached((a) => [...a, f.name])
      } catch (err) {
        setUploadErrors((e) => [...e, `${f.name}: ${err instanceof Error ? err.message : 'The file could not be uploaded.'}`])
      }
    }
    setUploading([])
    setUploadStates(undefined)
  }

  const send = useMutation({
    mutationFn: () => addGuestReply(token, reply.trim()),
    onSuccess: () => {
      setReply('')
      qc.invalidateQueries({ queryKey: ['guest-ticket', token] })
    },
  })

  // A follow-up of a closed ticket (#349): a new ticket, linked to this one,
  // whose own link is emailed. The response holds only its tracking number.
  const followUp = useMutation({ mutationFn: () => createGuestFollowUp(token) })

  // An old copy link, kept across the sign-in round trip (WP-24). With no
  // token in the address bar, a link kept in this tab is redeemed for the
  // ticket it opens, once the person is signed in and not left needing a
  // factor. A 403 for cleanup sends the browser to /mfa-cleanup and back here,
  // and the link stays kept for the second visit.
  const [redeem, setRedeem] = useState<'idle' | 'working' | 'signin' | 'gone' | 'failed'>(() =>
    token === '' && peekCCLink() !== null ? 'working' : 'idle',
  )
  useEffect(() => {
    if (token !== '') return
    const link = peekCCLink()
    if (link === null) return
    let live = true
    ;(async () => {
      let me
      try {
        me = await getMe()
      } catch {
        if (live) setRedeem('signin')
        return
      }
      if (me.mfa_cleanup_required) {
        // Remembered by openMfaCleanup as this page, so a verified proof comes back here.
        openMfaCleanup({ removedPasskey: false })
        return
      }
      try {
        const { ticket_id } = await redeemCCLink(link)
        forgetCCLink()
        window.location.href = `/tickets/${ticket_id}`
      } catch (err) {
        if (!live) return
        const status = axios.isAxiosError(err) ? err.response?.status : undefined
        if (status === 404) {
          forgetCCLink()
          setRedeem('gone')
        } else if (status === 401) {
          setRedeem('signin')
        } else {
          // Anything else keeps the link for another try.
          setRedeem('failed')
        }
      }
    })()
    return () => {
      live = false
    }
  }, [token])

  if (isLoading) {
    return <Shell><p className="text-sm text-fg-faint">Loading…</p></Shell>
  }

  // One message for every reason. The server does not say which, deliberately,
  // and repeating a guess back to the visitor would undo that.
  // Two different situations, and telling them apart matters.
  //
  // No token means the address bar has been cleared — a reload, a bookmark, a
  // shared URL. The link in the email almost certainly still works, so saying
  // "this link no longer works" would be false and would push the customer at
  // /track, which ROTATES: they would destroy the working link they still have
  // in order to be sent another.
  if (token === '') {
    if (redeem === 'working') {
      return <Shell><p className="text-sm text-fg-faint">Loading…</p></Shell>
    }
    // The kept link survives a reload, so a reload is the second try.
    if (redeem === 'failed') return <Shell><LoadFailed onRetry={() => window.location.reload()} /></Shell>
    if (redeem === 'signin' || redeem === 'gone') {
      return <Shell><BadLink token="" kind={redeem} /></Shell>
    }
    return (
      <Shell>
        <Card>
          <CardHeader><CardTitle className="text-lg">Open the link from your email</CardTitle></CardHeader>
          <CardContent className="space-y-3 text-sm text-fg-soft">
            <p>
              This page needs the full link we emailed you. Reloading or
              bookmarking it drops the part that identifies your ticket, which
              is deliberate — it keeps that part out of browser history and
              server logs.
            </p>
            <p>
              Your emailed link still works. If you cannot find it, you can{' '}
              <a href="/track" className="text-link underline">ask for a new one</a>.
            </p>
          </CardContent>
        </Card>
      </Shell>
    )
  }

  if (error instanceof GuestLinkInvalid) return <Shell><BadLink token={token} kind="invalid" /></Shell>
  if (!ticket) return <Shell><LoadFailed onRetry={() => void refetch()} /></Shell>

  return (
    <Shell>
      {/* The ticket is still in memory: keep it, and any reply being typed. */}
      {error && (
        <p role="status" className="mb-3 text-sm text-warning-fg">
          This page could not be refreshed, so it may be out of date.
        </p>
      )}
      <Card>
        <CardHeader>
          <div className="flex items-baseline justify-between gap-3 flex-wrap">
            <CardTitle className="text-lg wrap-anywhere">{ticket.subject}</CardTitle>
            <span className="text-xs font-mono text-fg-faint">{ticket.tracking_number}</span>
          </div>
          <p className="text-sm text-fg-faint mt-1 wrap-anywhere">Status: {ticket.status}</p>
        </CardHeader>
        <CardContent className="space-y-4">
          <TicketText text={ticket.description} format={ticket.description_format} className="text-sm text-fg" />

          {self && (
            <section aria-labelledby="copy-notice" className="space-y-2 rounded-md border p-3 text-sm text-fg-soft">
              <h2 id="copy-notice" className="font-medium text-fg">You were copied on this ticket</h2>
              {removed ? (
                <p role="status">You have been removed from this ticket. This link no longer works.</p>
              ) : (
                <>
                  <p>
                    {readOnlyCopy
                      ? 'You can read this ticket. You cannot reply to it or add files.'
                      : 'You will get updates on this ticket, and you can reply and add files.'}
                  </p>
                  {confirmRemove ? (
                    <div className="space-y-2">
                      <p>You will stop getting updates on this ticket, and this link will stop working.</p>
                      <div className="flex gap-2">
                        <Button type="button" variant="destructive" onClick={() => removeMe.mutate()} disabled={removeMe.isPending}>
                          Yes, remove me
                        </Button>
                        <Button type="button" variant="outline" onClick={() => setConfirmRemove(false)}>
                          Keep me copied
                        </Button>
                      </div>
                      {removeMe.isError && (
                        <p role="alert" className="text-danger-fg">We could not remove you. Please try again.</p>
                      )}
                    </div>
                  ) : (
                    <Button type="button" variant="outline" onClick={() => setConfirmRemove(true)}>
                      Remove me
                    </Button>
                  )}
                </>
              )}
            </section>
          )}

          {/* The guest's own link: a copy's list always has its own row. */}
          {copies && !self && (
            <GuestCopies token={token} copies={copies.ccs} closed={ticket.status === 'Closed'} />
          )}

          <div className="space-y-3 border-t pt-4">
            {ticket.replies.length === 0 && (
              <p className="text-sm text-fg-faint">No replies yet.</p>
            )}
            {ticket.replies.map((r) => (
              <div
                key={r.id}
                className={
                  r.from_you
                    ? 'rounded-md bg-info-soft p-3 text-sm'
                    : 'rounded-md bg-muted p-3 text-sm'
                }
              >
                <p className="text-xs text-fg-muted mb-1">
                  {/* Staff are described, never named: the server sends no
                      identity for a reply that is not the guest's own. */}
                  {guestReplyLabel(r.side)} ·{' '}
                  {new Date(r.created_at).toLocaleString()}
                </p>
                <TicketText text={r.body} format={r.body_format} className="text-fg" />
              </div>
            ))}
          </div>

          {/* A closed ticket is an archive: this link still reads it, and
              nothing writes to it (#349). Said here rather than leaving a
              reply box that could only fail. */}
          {ticket.status === 'Closed' ? (
            <div role="note" className="space-y-3 border-t pt-4 text-sm text-fg-muted">
              {/* Text only (#625): the follow-up has its own link, by email. */}
              <p>
                This ticket is closed, so it can no longer be replied to.{' '}
                {/* A copy may not open one: the server refuses it. */}
                {self
                  ? null
                  : ticket.has_follow_up && !followUp.isSuccess
                    ? 'A follow-up ticket has already been opened from it; look for the email we sent you.'
                    : 'If you still need help, you can open a follow-up ticket based on it.'}
              </p>
              {self || (ticket.has_follow_up && !followUp.isSuccess) ? null : followUp.isSuccess ? (
                <p role="status" className="text-success-fg">
                  Your follow-up ticket is{' '}
                  <span className="font-mono">{followUp.data}</span>. We have
                  emailed you a link to it.
                </p>
              ) : (
                <>
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => followUp.mutate()}
                    disabled={followUp.isPending}
                  >
                    {followUp.isPending ? 'Creating…' : 'Create follow-up'}
                  </Button>
                  {followUp.isError && (
                    <p role="alert" className="text-danger-fg">
                      {followUp.error instanceof GuestFollowUpRateLimited
                        ? 'Too many attempts. Please wait a minute and try again.'
                        : 'We could not create a follow-up. One may already exist for this ticket; look for the email we sent you.'}
                    </p>
                  )}
                </>
              )}
            </div>
          ) : readOnlyCopy ? null : (
            <form
              className="space-y-2 border-t pt-4"
              onSubmit={(e) => {
                e.preventDefault()
                if (reply.trim() && !isOverLimit(reply)) send.mutate()
              }}
            >
              <span id="guest-reply-label" className="sr-only">Add a reply</span>
              <MarkdownEditor
                value={reply}
                onChange={setReply}
                labelId="guest-reply-label"
                placeholder="Add a reply…"
              />
              <TextLimit value={reply} />
              {send.isError && (
                <p role="alert" className="text-sm text-danger-fg">
                  {axios.isAxiosError(send.error) && send.error.response?.status === 429
                    ? 'You have sent a lot of replies in the last hour. Please wait a while and try again.'
                    : 'We could not add your reply. The ticket may have been closed.'}
                </p>
              )}
              <Button type="submit" disabled={!reply.trim() || isOverLimit(reply) || send.isPending}>
                {send.isPending ? 'Sending…' : 'Send reply'}
              </Button>
            </form>
          )}

          {ticket.status !== 'Closed' && !readOnlyCopy && canAttach && (
            <div className="space-y-2 border-t pt-4">
              {/* The page cannot see files from an earlier visit (the guest read
                  has no attachment list), so this counts this visit's only. The
                  server holds the real cap and says so when it is reached. */}
              {attached.length >= perTicket ? (
                <p className="text-sm text-fg-muted">You have attached the most files that can be added to this ticket.</p>
              ) : attached.length >= perHour ? (
                <p className="text-sm text-fg-muted">You have used this hour&apos;s uploads. Reload this page later to add more.</p>
              ) : (
              <AttachmentUpload
                maxFiles={Math.min(perTicket - attached.length, perHour - attached.length)}
                maxFilesNote={
                  perHour < perTicket
                    ? `up to ${perHour - attached.length} ${perHour - attached.length === 1 ? 'file' : 'files'} now (${perTicket} per ticket)`
                    : undefined
                }
                files={uploading}
                onChange={(next) => sendFiles(next.slice(uploading.length))}
                uploadStates={uploadStates}
                maxBytes={site!.guest_attachment_max_bytes}
                allowedTypes={site!.attachment_allowed_types}
              />
              )}
              {attached.length > 0 && (
                <p role="status" className="text-sm text-success-fg wrap-anywhere">
                  Attached: {attached.join(', ')}
                </p>
              )}
              {uploadErrors.map((m, i) => (
                <p key={i} role="alert" className="text-sm text-danger-fg wrap-anywhere">{m}</p>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </Shell>
  )
}

// The bad-link card. The same words for every bad link, except the sign-in
// line, which every bad link gets (a copy's old link is not told apart from any
// other). A stored copy link is kept for the round trip when the person follows
// Sign in.
function BadLink({ token, kind }: { token: string; kind: 'invalid' | 'signin' | 'gone' }) {
  const lead =
    kind === 'signin' ? 'Sign in to open this ticket.'
      : kind === 'gone' ? 'This link no longer works.'
        : 'Links are replaced each time we update your ticket, and stop working 30 days after they are sent.'
  return (
    <Card>
      <CardHeader><CardTitle className="text-lg">This link no longer works</CardTitle></CardHeader>
      <CardContent className="space-y-3 text-sm text-fg-soft">
        <p>{lead}</p>
        <p>
          If you were copied on this ticket, <a href="/login" className="text-link underline" onClick={() => { if (token !== '') keepCCLink(token); rememberReturnTo('/g') }}>Sign in</a>{' '}
          to open it.
        </p>
        <p>
          You can{' '}
          <a href="/track" className="text-link underline">request a new link</a>{' '}
          with your tracking number and email address.
        </p>
      </CardContent>
    </Card>
  )
}

// A fault or a lost connection, which says nothing about the link. No offer of a
// new one here: asking for it would replace the link the visitor already has.
function LoadFailed({ onRetry }: { onRetry: () => void }) {
  return (
    <Card>
      <CardHeader><CardTitle className="text-lg">We could not open that ticket</CardTitle></CardHeader>
      <CardContent className="space-y-3 text-sm text-fg-soft">
        <p role="alert">
          This does not mean your link has stopped working. Check your connection, wait a minute, then try again.
        </p>
        <Button type="button" variant="outline" onClick={onRetry}>Try again</Button>
      </CardContent>
    </Card>
  )
}

function Shell({ children }: { children: React.ReactNode }) {
  return (
    <div className="min-h-screen bg-canvas flex items-start justify-center p-4">
      <div className="max-w-2xl w-full mt-8">{children}</div>
    </div>
  )
}
