import { useEffect, useRef, useState } from 'react'
import { TicketText } from '@/components/TicketText'
import { useParams, Link } from '@tanstack/react-router'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  getTicket,
  listReplies,
  listStatusHistory,
  resolveTicket,
  reopenTicket,
  createFollowUp,
  closeTicket,
  updateTicket,
  listAttachments,
} from '@/api/tickets'
import { TagInput } from '@/components/TagInput'
import { ClassificationPanel } from '@/components/ticket/ClassificationPanel'
import { QueryError } from '@/components/QueryError'
import { LinkedTicketsPanel } from '@/components/ticket/LinkedTicketsPanel'
import { PriorityControl } from '@/components/ticket/PriorityControl'
import { AuditFeed } from '@/components/ticket/AuditFeed'
import { FollowersPanel } from '@/components/ticket/FollowersPanel'
import { ChangeRequesterControl } from '@/components/ticket/ChangeRequesterControl'
import { CopiedOnCard, type CopiedOnView } from '@/components/ticket/CopiedOnCard'
import { CustomFieldsPanel } from '@/components/ticket/CustomFieldsPanel'
import { ReplyComposer } from '@/components/ticket/ReplyComposer'
import { AttachmentList, QuarantineBanner } from '@/components/ticket/AttachmentList'
import { getSiteConfig, listAssignableStaff, listStatuses, type AssignableStaff } from '@/api/admin'
import { listTicketCCs } from '@/api/tickets'
import { apiRefusal, extractError } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { useResolvedTheme } from '@/store/theme'
import { mayAddCopies } from '@/lib/copyPosition'
import { readableStatusColor } from '@/lib/statusColor'
import { replyByline } from '@/lib/replyByline'
import { StatusDot } from '@/components/ticket/StatusDot'
import { Layout } from '@/components/Layout'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Spinner } from '@/components/ui/spinner'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/api/client'
import type { Group, SourceChannel, StatusHistoryEntry } from '@/api/types'
import { everResolved } from '@/lib/everResolved'
import { priorityVariant } from '@/lib/format'
import { ReopenedBadge } from '@/components/ticket/ReopenedBadge'
import { SLAIndicator } from '@/components/ticket/SLAIndicator'

// How the server's channel values read on the page (#130).
const SOURCE_CHANNEL_LABEL: Record<SourceChannel, string> = {
  web: 'via web',
  api: 'via API',
  mcp: 'via MCP',
  guest: 'via guest form',
  phone: 'via phone',
}

function formatDate(iso: string) {
  return new Date(iso).toLocaleString()
}

// Fetches the shared /api/v1/groups list (accessible to staff+admin).
async function listGroupsShared(): Promise<Group[]> {
  const res = await api.get<Group[]>('/groups')
  return res.data
}

// ── Assignee panel ────────────────────────────────────────────────────────────

interface AssigneePanelProps {
  ticketId: string
  assigneeUserId?: string
  assigneeGroupId?: string
  users: AssignableStaff[]
  // haveStaffList says the list above actually loaded. Without it the panel
  // cannot tell "this assignee has left" from "I could not read the list",
  // and the first version of this guessed the first — so for a staff member,
  // who could not read the list at all, every live colleague was reported as
  // having left.
  haveStaffList: boolean
  groups: Group[]
  // meId and closed drive "Assign to me": offered only on an unassigned ticket
  // that is not Resolved or Closed.
  meId?: string
  closed: boolean
  onUpdated: () => void
}

function AssigneePanel({ ticketId, assigneeUserId, assigneeGroupId, users, haveStaffList, groups, meId, closed, onUpdated }: AssigneePanelProps) {
  const [mode, setMode] = useState<'user' | 'group'>('user')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')

  const assignMutation = useMutation({
    mutationFn: () => {
      if (mode === 'user') {
        return updateTicket(ticketId, { assignee_user_id: selectedId || undefined, assignee_group_id: undefined })
      } else {
        return updateTicket(ticketId, { assignee_group_id: selectedId || undefined, assignee_user_id: undefined })
      }
    },
    onSuccess: () => {
      setSelectedId('')
      setError('')
      onUpdated()
    },
    onError: (err) => setError(extractError(err)),
  })

  // The ticket's group is sent back with the user. The server's Assign sets
  // both assignee fields from the request, so a user-only PATCH would clear the
  // group; "Assign to me" keeps it (#444). A user-only PATCH keeps an archived
  // group (the server does; S-4) but clears an active one. The key is left out when there is no
  // group, so the body is exactly {assignee_user_id} then.
  const assignToMeMutation = useMutation({
    mutationFn: () =>
      updateTicket(ticketId, {
        assignee_user_id: meId,
        ...(assigneeGroupId ? { assignee_group_id: assigneeGroupId } : {}),
      }),
    onSuccess: () => { setError(''); onUpdated() },
    onError: (err) => setError(extractError(err)),
  })

  const unassignMutation = useMutation({
    // clear_assignee, not two undefineds: JSON.stringify drops undefined keys,
    // so the old body serialised to {} and the server skipped the assign
    // branch entirely — the button reported success and changed nothing.
    mutationFn: () => updateTicket(ticketId, { clear_assignee: true }),
    onSuccess: () => { setError(''); onUpdated() },
    onError: (err) => setError(extractError(err)),
  })

  const currentUser = users.find((u) => u.id === assigneeUserId)
  const currentGroup = groups.find((g) => g.id === assigneeGroupId)

  // Everyone in the list can be NAMED; only some can be PICKED. A suspended
  // colleague still holds the tickets they were given, so their name belongs
  // on those tickets — they just should not be offered for new ones.
  const staffUsers = users.filter((u) => u.assignable)

  return (
    <div className="space-y-2">
      {/* Current assignee */}
      <div className="text-sm wrap-anywhere">
        {currentUser ? (
          <span className="font-medium">{currentUser.display_name}</span>
        ) : currentGroup ? (
          <span className="inline-flex items-center gap-1 font-medium">
            <span className="h-2 w-2 rounded-full bg-chart-blue" />
            {currentGroup.name}{currentGroup.active ? '' : ' (archived)'}
          </span>
        ) : assigneeUserId && haveStaffList ? (
          // Assigned to somebody who is not in the list of people work can be
          // given to — a deleted account. Saying "Unassigned" here was a lie
          // the page told about its own history: a resolved ticket keeps its
          // assignee deliberately, so the record shows who handled it, and the
          // page was erasing exactly that.
          //
          // Only when the list actually loaded. The first version of this said
          // "Former staff member" whenever the list was empty, which for a
          // staff member was always — so every live colleague was reported as
          // having left. A page that cannot tell should say nothing, not guess.
          <span className="text-fg-faint italic">Former staff member</span>
        ) : assigneeUserId ? (
          <span className="text-fg-faint">Assigned</span>
        ) : (
          <span className="text-fg-faint">Unassigned</span>
        )}
      </div>

      {!assigneeUserId && !closed && meId && (
        <button
          className="min-h-6 rounded px-1 py-1 text-xs text-link hover:underline"
          onClick={() => assignToMeMutation.mutate()}
          disabled={assignToMeMutation.isPending}
        >
          Assign to me
        </button>
      )}

      {/* Assignment controls */}
      <div className="flex gap-1 text-xs">
        <button
          className={`min-h-6 rounded px-2.5 py-1.5 ${mode === 'user' ? 'bg-selected-strong text-selected-fg font-medium' : 'text-fg-faint hover:text-fg-soft'}`}
          onClick={() => setMode('user')}
        >
          User
        </button>
        <button
          className={`min-h-6 rounded px-2.5 py-1.5 ${mode === 'group' ? 'bg-selected-strong text-selected-fg font-medium' : 'text-fg-faint hover:text-fg-soft'}`}
          onClick={() => setMode('group')}
        >
          Group
        </button>
      </div>

      <div className="flex gap-2">
        <Select
          className="h-8 text-xs flex-1"
          aria-label={mode === 'user' ? 'Staff member to assign' : 'Group to assign'}
          value={selectedId}
          onChange={(e) => setSelectedId(e.target.value)}
        >
          <option value="">{mode === 'user' ? 'Select staff member…' : 'Select group…'}</option>
          {mode === 'user'
            ? staffUsers.map((u) => (
                <option key={u.id} value={u.id}>{u.display_name}</option>
              ))
            : groups.filter((g) => g.active).map((g) => (
                <option key={g.id} value={g.id}>{g.name}</option>
              ))}
        </Select>
        <Button
          size="sm"
          className="h-8 text-xs"
          onClick={() => assignMutation.mutate()}
          disabled={!selectedId || assignMutation.isPending}
        >
          Assign
        </Button>
      </div>

      {(assigneeUserId || assigneeGroupId) && (
        <button
          className="min-h-6 rounded px-1 py-1 text-xs text-fg-faint hover:text-fg-muted"
          onClick={() => unassignMutation.mutate()}
          disabled={unassignMutation.isPending}
        >
          Clear assignment
        </button>
      )}
      {error && <p role="alert" className="text-xs text-danger-fg">{error}</p>}
    </div>
  )
}

// ── Canned response picker ─────────────────────────────────────────────────────

// The page's own notice for a ticket the caller changed out of their own reach
// (#857): a scoped staff member who was the requester. It takes focus, since
// the control that had it is gone with the page.
function MovedAwayNotice() {
  const ref = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    ref.current?.focus()
  }, [])
  return (
    <div className="space-y-2">
      <p role="status" tabIndex={-1} ref={ref} className="text-fg focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2">
        The requester was changed. You can no longer open this ticket.
      </p>
      <Link to="/tickets" className="text-sm underline">Back to the ticket list</Link>
    </div>
  )
}

// The router reuses this component when only the id changes (browser Back
// between two linked tickets). The key gives each ticket its own state;
// without it a reply draft or a file could be sent to the wrong ticket.
export function TicketDetailPage() {
  const { id } = useParams({ from: '/tickets/$id' })
  return <TicketDetail key={id} id={id} />
}

function TicketDetail({ id }: { id: string }) {
  const { user } = useAuthStore()
  const qc = useQueryClient()
  const [movedAway, setMovedAway] = useState(false)
  // The notes being typed for "Resolve with notes"; null while its form is shut.
  const [resolveNotes, setResolveNotes] = useState<string | null>(null)

  const { data: ticket, isLoading, error } = useQuery({
    queryKey: ['ticket', id],
    queryFn: () => getTicket(id),
    // A 404 is an answer, not a fault: the page shows it at once, rather than
    // after the application's one retry (about a second of the old page).
    retry: (failures, err) => apiRefusal(err).status !== 404 && failures < 1,
    // The server computes SLA status at fetch time; re-polling is simpler
    // and less error-prone than re-deriving color against a ticking clock in
    // the browser. 60s is finer than the 80% band of any realistic target,
    // and only runs at all once this ticket has actually shown a status —
    // an instance with SLA off never polls for it.
    refetchInterval: (query) => (query.state.data?.sla != null ? 60_000 : false),
  })

  // Copy recipients (G7 r1 S1, S2). Whether they are on comes from /site, the
  // same read the other pages make. While they are off a requester is not
  // asked for the list (the server refuses it with a 403), so the card and its
  // alert stay away; staff still read it to clear it.
  const { data: site } = useQuery({ queryKey: ['site-config'], queryFn: getSiteConfig, retry: false })
  const ccsOn = site?.ticket_cc_enabled === true
  const roleStaff = user?.role === 'staff' || user?.role === 'admin'

  // WP-22: the viewer's own copy row, when they are copied on this ticket. The
  // server answers a copy with its own row only, marked self, and a staff member
  // in the copy persona gets the same. Its tier decides the page: a read-only copy
  // gets no reply composer. The list is shared with the Copied on card.
  const { data: copyRows = [] } = useQuery({
    queryKey: ['ccs', id],
    queryFn: () => listTicketCCs(id),
    enabled: !!ticket && (ccsOn || roleStaff),
  })
  const selfCopy = copyRows.find((r) => r.self)
  const readOnlyCopy = selfCopy?.access === 'read'

  // G7 r1 (S2): a staff member copied outside their scope is the copy persona on
  // that ticket (design §2.7): the requester's side, with no staff controls. The
  // server answers them with a self row, so the self row decides it here.
  const isStaffOrAdmin = roleStaff && !selfCopy
  const isAdmin = user?.role === 'admin' && !selfCopy
  const copiedView: CopiedOnView = selfCopy ? 'copy' : isStaffOrAdmin ? 'staff' : 'requester'

  const repliesQuery = useQuery({
    queryKey: ['replies', id],
    queryFn: () => listReplies(id),
    enabled: !!ticket,
  })
  const replies = repliesQuery.data ?? []

  const { data: statusHistory = [] } = useQuery({
    queryKey: ['statusHistory', id],
    queryFn: () => listStatusHistory(id),
    // History is for staff (Erik, 2026-10-15): the API refuses a requester, and
    // the thread shows them the conversation only.
    enabled: !!ticket && isStaffOrAdmin,
  })

  type TimelineItem =
    | { kind: 'reply'; ts: string; data: typeof replies[0] }
    | { kind: 'status'; ts: string; data: StatusHistoryEntry }

  const timeline: TimelineItem[] = [
    ...replies.map((r) => ({ kind: 'reply' as const, ts: r.created_at, data: r })),
    ...statusHistory.map((h) => ({ kind: 'status' as const, ts: h.created_at, data: h })),
  ].sort((a, b) => new Date(a.ts).getTime() - new Date(b.ts).getTime())

  const { data: statuses = [] } = useQuery({
    queryKey: ['statuses'],
    queryFn: listStatuses,
  })


  // The staff-readable list, not /admin/users.
  //
  // listUsers answers 403 to anybody who is not an administrator, so for a
  // staff member this query failed silently, the list was empty, and the
  // assignee picker had nothing in it — while the server would have accepted
  // the assignment perfectly well.
  const { data: allUsers = [], isSuccess: haveStaffList } = useQuery({
    queryKey: ['assignable-staff'],
    queryFn: listAssignableStaff,
    enabled: isStaffOrAdmin,
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups-shared'],
    queryFn: listGroupsShared,
    enabled: isStaffOrAdmin,
  })

  const attachmentsQuery = useQuery({
    queryKey: ['attachments', id],
    queryFn: () => listAttachments(id),
    enabled: !!ticket,
  })
  const attachments = attachmentsQuery.data ?? []

  const statusName = statuses.find((s) => s.id === ticket?.status_id)?.name ?? '…'
  const statusColor = statuses.find((s) => s.id === ticket?.status_id)?.color
  // Text and border in dark are lightened until they read; the dot keeps the raw colour (#709).
  const theme = useResolvedTheme()
  const statusInk = readableStatusColor(statusColor, theme)

  const statusMutation = useMutation({
    mutationFn: (statusId: string) => updateTicket(id, { status_id: statusId }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['statusHistory', id] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
    },
  })

  const resolveMutation = useMutation({
    mutationFn: (notes?: string) => resolveTicket(id, notes),
    onSuccess: () => {
      setResolveNotes(null)
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['statusHistory', id] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
    },
  })

  // Force-reopen, for the roles closed_reopen_policy allows (#349). The
  // button is only shown when the ticket response says can_reopen.
  const reopenMutation = useMutation({
    mutationFn: () => reopenTicket(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['statusHistory', id] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
    },
    onError: () => {
      // A 409 means this page is stale (the setting changed, or someone else
      // already reopened it): refetch so the header and the button show the
      // truth.
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['statusHistory', id] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
    },
  })

  // The way forward from a Closed ticket (#349). Closed is terminal by
  // default, so staff and admin open a new ticket linked to it. The new
  // ticket is offered as a link rather than navigated to, so the closed one
  // stays on screen until they choose.
  const followUpMutation = useMutation({
    mutationFn: () => createFollowUp(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['links', id] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
    },
  })

  const closeMutation = useMutation({
    mutationFn: () => closeTicket(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['ticket', id] })
      qc.invalidateQueries({ queryKey: ['statusHistory', id] })
      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
      qc.invalidateQueries({ queryKey: ['tickets'] })
    },
  })

  // Whichever of the three last failed. They are mutually exclusive in
  // practice — a ticket is never resolvable and closed-and-continuable at once.
  const lifecycleError =
    (resolveMutation.isError && extractError(resolveMutation.error)) ||
    (reopenMutation.isError && extractError(reopenMutation.error)) ||
    (followUpMutation.isError && extractError(followUpMutation.error)) ||
    (closeMutation.isError && extractError(closeMutation.error)) ||
    ''

  if (movedAway) return <Layout><MovedAwayNotice /></Layout>
  if (isLoading) return <Layout><div className="flex justify-center py-12"><Spinner size="lg" /></div></Layout>
  // A failed refresh is not a lost ticket: while one is in memory the page (and
  // a reply being typed) stays. A 404 is the exception, it says access is gone.
  if (!ticket || apiRefusal(error).status === 404) {
    // Not every failure here is a missing ticket: a 500 or a proxy's 503 is
    // not about this ticket at all. A 404 covers both "does not exist" and
    // "exists, not yours to read" — the server answers the same way for
    // both on purpose, so there is no third case to distinguish here; see
    // #174.
    const { status, message } = apiRefusal(error)
    const text =
      status === 404 ? 'Ticket not found.'
      : message ? message
      : status ? `This ticket could not be loaded (error ${status}).`
      : 'This ticket could not be loaded.'
    return <Layout><p role="alert" className="text-danger-fg">{text}</p></Layout>
  }

  const canResolve = isStaffOrAdmin && statusName !== 'Resolved' && statusName !== 'Closed'
  // Closed is read-only for requesters and terminal by default (#349). Staff
  // and admin cannot reopen it unless the instance's closed_reopen_policy lets
  // their role (the server says so in can_reopen); the way forward is a linked
  // follow-up ticket either way. A Resolved ticket is still moved with the
  // status selector, or reopened by its requester's reply inside the window.
  const isClosed = statusName === 'Closed'
  // Staff and admin may open one from any closed ticket; a requester from their
  // own (the server holds them to one, and to what a normal create allows).
  // Once a requester's one exists the button goes and the link takes its place:
  // the server would only refuse it (#625). Staff are not limited, so theirs stays.
  // A copy may not open one at all.
  const existingFollowUp = isClosed ? ticket.follow_up : undefined
  const canFollowUp = isClosed && !selfCopy && (isStaffOrAdmin || !existingFollowUp)
  const canReopen = isStaffOrAdmin && isClosed && ticket.can_reopen === true
  const canClose = isAdmin && statusName === 'Resolved'

  return (
    <Layout>
      <div className="space-y-6">
        <QuarantineBanner attachments={attachments} />
        {error && (
          <p role="status" className="text-sm text-warning-fg">
            This ticket could not be refreshed, so it may be out of date.
          </p>
        )}

        {/* Header */}
        {/* Below md the action buttons wrap onto their own row under the title
            block (#480): beside it they left the title and tracking number a
            column of ~120px at 375px and ran the number under "Reopen". */}
        <div className="flex flex-col gap-4 md:flex-row md:items-start md:justify-between">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-x-2 text-sm text-fg-faint">
              <span className="whitespace-nowrap">{ticket.tracking_number}</span>
              <span>·</span>
              <span>Opened {formatDate(ticket.created_at)}</span>
              {isStaffOrAdmin && ticket.source_channel && (
                <>
                  <span>·</span>
                  <span data-testid="source-channel-line">{SOURCE_CHANNEL_LABEL[ticket.source_channel]}</span>
                </>
              )}
            </div>
            <h1 className="text-2xl font-bold text-fg wrap-anywhere">{ticket.subject}</h1>
            {isStaffOrAdmin && (
              <p data-testid="requester-line" className="text-sm text-fg-muted wrap-anywhere">
                Requester:{' '}
                {ticket.requester ? (
                  <>
                    <span className="font-medium text-fg">{ticket.requester.name}</span>{' '}
                    ({ticket.requester.email})
                  </>
                ) : (
                  <span className="text-fg-faint">unknown</span>
                )}
                {/* #857: staff and administrators only. The server decides again. */}
                <ChangeRequesterControl ticketId={id} onMovedAway={() => setMovedAway(true)} />
              </p>
            )}
            <div className="flex items-center gap-2 flex-wrap">
              <span
                className="inline-flex max-w-full items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium"
                style={{ borderColor: statusInk, color: statusInk }}
              >
                <StatusDot color={statusColor} />
                <span className="min-w-0 wrap-anywhere">{statusName}</span>
              </span>
              <Badge variant={priorityVariant(ticket.priority) as never}>
                {ticket.priority}
              </Badge>
              {isStaffOrAdmin && <ReopenedBadge reopenCount={ticket.reopen_count} statusName={statuses.find((s) => s.id === ticket.status_id)?.name} />}
              <SLAIndicator sla={ticket.sla} />
            </div>
          </div>

          <div className="flex flex-wrap gap-2 md:shrink-0">
            {canResolve && (
              <>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => resolveMutation.mutate(undefined)}
                  // It sends no notes, so it must not discard typed ones.
                  disabled={resolveMutation.isPending || !!resolveNotes?.trim()}
                >
                  Mark Resolved
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  aria-expanded={resolveNotes !== null}
                  // Shuts only an empty form; typed text is discarded by Cancel alone.
                  onClick={() => setResolveNotes((n) => (n === null ? '' : n.trim() ? n : null))}
                  disabled={resolveMutation.isPending}
                >
                  Resolve with notes
                </Button>
              </>
            )}
            {canClose && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => closeMutation.mutate()}
                disabled={closeMutation.isPending}
              >
                Close Ticket
              </Button>
            )}
            {canReopen && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => reopenMutation.mutate()}
                disabled={reopenMutation.isPending}
              >
                Reopen
              </Button>
            )}
            {canFollowUp && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => followUpMutation.mutate()}
                disabled={followUpMutation.isPending || followUpMutation.isSuccess}
              >
                Create follow-up
              </Button>
            )}
          </div>
        </div>

        {canResolve && resolveNotes !== null && (
          <form
            className="space-y-2 rounded-md border border-border bg-card p-4"
            onSubmit={(e) => {
              e.preventDefault()
              if (resolveNotes.trim()) resolveMutation.mutate(resolveNotes.trim())
            }}
          >
            <Label htmlFor="resolve-notes">Resolution notes</Label>
            <Textarea
              id="resolve-notes"
              autoFocus
              rows={3}
              value={resolveNotes}
              onChange={(e) => setResolveNotes(e.target.value)}
              aria-describedby="resolve-notes-who"
            />
            <p id="resolve-notes-who" className="text-sm text-fg-soft">
              The requester can read these notes.
            </p>
            <div className="flex gap-2">
              <Button type="submit" size="sm" disabled={!resolveNotes.trim() || resolveMutation.isPending}>
                Resolve ticket
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => setResolveNotes(null)}>
                Cancel
              </Button>
            </div>
          </form>
        )}

        {/* The server explains why it refused — a transition the lifecycle
            does not allow, a ticket outside this staff member's scope, an
            expired session. Without this the button simply re-enabled and
            the status did not change, which reads as the app being broken.
            The status picker below already did this; these three did not. */}
        {lifecycleError && (
          <p role="alert" className="text-sm text-danger-fg">{lifecycleError}</p>
        )}

        {followUpMutation.isSuccess && (
          <p role="status" className="text-sm text-success-fg">
            Follow-up created:{' '}
            <Link
              to="/tickets/$id"
              params={{ id: followUpMutation.data.id }}
              className="font-medium underline"
            >
              {followUpMutation.data.tracking_number}
            </Link>
          </p>
        )}

        {existingFollowUp && !followUpMutation.isSuccess && (
          <p className="text-sm text-fg-soft">
            A follow-up has been opened:{' '}
            <Link
              to="/tickets/$id"
              params={{ id: existingFollowUp.id }}
              className="font-medium underline"
            >
              {existingFollowUp.tracking_number}
            </Link>
          </p>
        )}

        {/* A closed ticket is an archive. Said once, near the top, so a
            requester who cannot find the reply box knows it is not a bug. */}
        {isClosed && (
          <p role="note" className="rounded-md border border-border bg-subtle p-3 text-sm text-fg-soft">
            {isStaffOrAdmin
              ? canReopen
                ? 'This ticket is closed. You can reopen it, or use “Create follow-up” to continue the work in a new, linked ticket.'
                : 'This ticket is closed and cannot be reopened. Use “Create follow-up” to continue the work in a new, linked ticket.'
              : selfCopy
                ? 'This ticket is closed and read-only.'
              : existingFollowUp
                ? 'This ticket is closed and read-only. A follow-up ticket has been opened from it.'
                : 'This ticket is closed and read-only. If you still need help, use “Create follow-up” to open a new ticket based on this one.'}
          </p>
        )}

        {/* Below md this stacks: main column first, then what is the sidebar
            above it as full-width cards beneath — not the three-column grid
            shrunk, which at 390px would leave each column ~90px wide. */}
        <div className="grid grid-cols-1 gap-6 md:grid-cols-3">
          {/* Main column */}
          <div className="space-y-6 min-w-0 md:col-span-2">
            {/* Description */}
            <Card>
              <CardHeader>
                <CardTitle className="text-sm text-fg-faint">Description</CardTitle>
              </CardHeader>
              <CardContent>
                {ticket.description ? (
                  <TicketText text={ticket.description} format={ticket.description_format} className="text-sm" />
                ) : (
                  <p className="text-sm text-fg-faint">No description provided.</p>
                )}
              </CardContent>
            </Card>

            {/* A reopen keeps the last notes, so they are labelled as earlier
                ones while the ticket is open again. */}
            {statuses.length > 0 && ticket.resolution_notes && (
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm text-fg-faint">
                    {statusName === 'Resolved' || isClosed ? 'Resolution notes' : 'Notes from the last resolution'}
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <TicketText text={ticket.resolution_notes} format="plain" className="text-sm" />
                </CardContent>
              </Card>
            )}

            {/* Timeline */}
            <div className="space-y-2">
              <h2 className="text-base font-semibold text-fg">Timeline</h2>
              <QueryError query={repliesQuery} what="the replies" />
              {timeline.length === 0 && repliesQuery.isSuccess && (
                <p className="text-sm text-fg-faint">No activity yet.</p>
              )}
              {timeline.map((item) => {
                if (item.kind === 'reply') {
                  const r = item.data
                  return (
                    <div
                      key={r.id}
                      className={`rounded-lg border p-4 text-sm ${r.internal ? 'border-warning-border bg-warning-soft' : 'bg-card'}`}
                    >
                      <div className="mb-1 flex items-center justify-between gap-2 text-xs text-fg-faint">
                        {/* The name, not the id. This printed r.author_id,
                            so every reply from a registered account showed as
                            a bare UUID and nobody could tell who had said
                            what. A reply with no author came from a guest —
                            that is the only way it is null. */}
                        <span className="min-w-0 wrap-anywhere" title={replyByline(r, copiedView === 'copy')}>
                          {replyByline(r, copiedView === 'copy')}
                        </span>
                        <span className="flex items-center gap-2">
                          {r.internal && <span className="text-warning-fg-strong font-medium">Internal note</span>}
                          {formatDate(r.created_at)}
                        </span>
                      </div>
                      <TicketText text={r.body} format={r.body_format} />
                    </div>
                  )
                }
                // Status history event
                const h = item.data
                return (
                  <div key={h.id} className="flex items-center gap-3 py-1 text-xs text-fg-faint">
                    <div className="flex-1 border-t border-border" />
                    <span className="min-w-0 text-center wrap-anywhere">
                      {h.from_status_id ? (
                        <>
                          <span style={{ color: readableStatusColor(h.from_status_color || undefined, theme) }} className="font-medium">
                            {h.from_status_name}
                          </span>
                          {' → '}
                          <span style={{ color: readableStatusColor(h.to_status_color || undefined, theme) }} className="font-medium">
                            {h.to_status_name}
                          </span>
                          {h.changed_by_masked
                            ? ' · Requester (name hidden)'
                            : h.changed_by_name ? ` · ${h.changed_by_name}` : ' · System'}
                        </>
                      ) : (
                        <>
                          Ticket opened as{' '}
                          <span style={{ color: readableStatusColor(h.to_status_color || undefined, theme) }} className="font-medium">
                            {h.to_status_name}
                          </span>
                        </>
                      )}
                      {' · '}
                      {formatDate(h.created_at)}
                    </span>
                    <div className="flex-1 border-t border-border" />
                  </div>
                )
              })}
            </div>

            {/* Reply / work log form */}
            {/* Staff and admin may reply to, annotate and attach to a closed
                ticket: the API always allowed it (#625). Requesters cannot. */}
            {readOnlyCopy && (
              <p role="note" className="rounded-md border border-border bg-subtle p-3 text-sm text-fg-soft">
                You can read this conversation. You were copied on it, so you cannot reply or attach files here.
              </p>
            )}
            {(!isClosed || isStaffOrAdmin) && !readOnlyCopy && (
              <>
                {isClosed && (
                  <p className="text-sm text-fg-faint">Replying does not reopen this ticket.</p>
                )}
                <ReplyComposer
                  ticketId={id}
                  isStaffOrAdmin={isStaffOrAdmin}
                  copyCount={ccsOn ? copyRows.length : 0}
                  canAttach={!selfCopy || site?.ticket_cc_attachments_enabled === true}
                />
              </>
            )}
          </div>

          {/* Sidebar */}
          <div className="space-y-4">
            {isStaffOrAdmin && (
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
                    Assignee
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <AssigneePanel
                    ticketId={id}
                    assigneeUserId={ticket.assignee_user_id}
                    assigneeGroupId={ticket.assignee_group_id}
                    users={allUsers}
                    haveStaffList={haveStaffList}
                    groups={groups}
                    meId={user?.id}
                    closed={statusName === 'Resolved' || statusName === 'Closed'}
                    onUpdated={() => {
                      qc.invalidateQueries({ queryKey: ['ticket', id] })
                      qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
                      qc.invalidateQueries({ queryKey: ['tickets'] })
                    }}
                  />
                </CardContent>
              </Card>
            )}

            {/* No status picker on a Closed ticket unless this viewer may
                reopen it (#349): otherwise every other option would only be
                refused. */}
            {isStaffOrAdmin && (!isClosed || canReopen) && (
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
                    Status
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <Select
                    aria-label="Ticket status"
                    className="h-8 text-xs w-full"
                    value={ticket.status_id}
                    onChange={(e) => statusMutation.mutate(e.target.value)}
                    disabled={statusMutation.isPending}
                  >
                    {/* An inactive status is retired: the server refuses a move
                        into it, so it is not offered. The ticket's own status
                        stays listed or the select would show the wrong one. */}
                    {statuses.filter((s) => s.active || s.id === ticket.status_id).map((s) => (
                      <option key={s.id} value={s.id}>{s.name}</option>
                    ))}
                  </Select>
                  {statusMutation.isError && (
                    <p role="alert" className="mt-1 text-xs text-danger-fg">{extractError(statusMutation.error)}</p>
                  )}
                </CardContent>
              </Card>
            )}

            <CustomFieldsPanel
              ticketId={id}
              categoryId={ticket.category_id}
              typeId={ticket.type_id}
              itemId={ticket.item_id}
              isStaffOrAdmin={isStaffOrAdmin}
              lockedClosed={!isAdmin && everResolved(ticket)}
              resolveOpen={canResolve}
            />

            {/* Staff-only. Tags carry internal classification, and the API
                refuses them for reporting users, so rendering this would only
                produce a failed request. */}
            {isStaffOrAdmin && (
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
                    Tags
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <TagInput ticketId={id} readonly={false} />
                </CardContent>
              </Card>
            )}

            {isStaffOrAdmin && <LinkedTicketsPanel ticketId={id} />}

            {(ccsOn || isStaffOrAdmin || selfCopy) && (
              <CopiedOnCard ticketId={id} view={copiedView} canAdd={mayAddCopies(site, roleStaff)} />
            )}

            {/* Staff always see who follows (#441); the API refuses a requester. */}
            {isStaffOrAdmin && <FollowersPanel ticketId={id} />}

            {/* Staff-only display and a staff-only route: the API refuses the
                audit feed (and /history) to a requester with 403, since
                requesters see the ticket's current state and conversation,
                not its history. This keeps the page from asking. */}
            {isStaffOrAdmin && <AuditFeed ticketId={id} />}

            {(attachments.length > 0 || attachmentsQuery.isError) && (
              <Card>
                <CardHeader className="pb-2">
                  <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
                    Attachments
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <QueryError query={attachmentsQuery} what="the attachments" />
                  <AttachmentList ticketId={id} attachments={attachments} />
                </CardContent>
              </Card>
            )}

            <ClassificationPanel
              ticketId={id}
              categoryId={ticket.category_id}
              typeId={ticket.type_id}
              itemId={ticket.item_id}
              canEdit={isStaffOrAdmin}
              locked={statusName === 'Resolved' || statusName === 'Closed'}
            />

            <Card>
              <CardHeader className="pb-2">
                <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
                  Details
                </CardTitle>
              </CardHeader>
              <CardContent className="space-y-2 text-sm">
                {isStaffOrAdmin ? (
                  // Staff and admin change it here; the header badge stays.
                  // Stacked rather than side by side so the select has the
                  // card's full width at 390px. Resolved and Closed lock it:
                  // the server answers 409 ticket_closed there.
                  <div className="space-y-1">
                    <span className="text-fg-faint">Priority</span>
                    <PriorityControl
                      ticketId={id}
                      priority={ticket.priority}
                      locked={statusName === 'Resolved' || statusName === 'Closed'}
                    />
                  </div>
                ) : (
                  <div className="flex justify-between">
                    <span className="text-fg-faint">Priority</span>
                    <Badge variant={priorityVariant(ticket.priority) as never}>{ticket.priority}</Badge>
                  </div>
                )}
                <div className="flex justify-between">
                  <span className="text-fg-faint">Created</span>
                  <span className="text-right text-xs">{formatDate(ticket.created_at)}</span>
                </div>
                {ticket.resolved_at && (
                  <div className="flex justify-between">
                    <span className="text-fg-faint">Resolved</span>
                    <span className="text-right text-xs">{formatDate(ticket.resolved_at)}</span>
                  </div>
                )}
              </CardContent>
            </Card>
          </div>
        </div>
      </div>
    </Layout>
  )
}
