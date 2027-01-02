import { useState, useRef, useEffect, useMemo } from 'react'
import { useQuery, useMutation, useQueryClient, useQueries } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { listLinks, addLink, removeLink, listTickets, getTicket, resolveTicket, duplicateResolutionNotes, addDuplicateLinkAndResolve } from '@/api/tickets'
import { isLoneLetter } from '@/lib/ticketSearch'
import { listStatuses } from '@/api/admin'
import { extractError } from '@/api/client'
import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Select } from '@/components/ui/select'
import { Badge } from '@/components/ui/badge'
import { XIcon } from 'lucide-react'
import type { TicketLink, LinkType, Ticket } from '@/api/types'

interface LinkedTicketsPanelProps {
  ticketId: string
}

// Keyed on LinkType so a missing value fails TypeScript compilation.
const LABELS: Record<LinkType, { asSource: string; asTarget: string }> = {
  related_to: { asSource: 'Related to', asTarget: 'Related to' },
  parent_child: { asSource: 'Child', asTarget: 'Parent' },
  caused_by: { asSource: 'Caused by', asTarget: 'Cause of' },
  duplicate_of: { asSource: 'Duplicate of', asTarget: 'Duplicated by' },
}

// Options for the relation select: UI labels and their backend mapping
const RELATION_OPTIONS = [
  { key: 'related_to', label: 'Related to', link_type: 'related_to' as const, reversed: false },
  { key: 'parent_of', label: 'Parent of', link_type: 'parent_child' as const, reversed: false },
  { key: 'child_of', label: 'Child of', link_type: 'parent_child' as const, reversed: true },
  { key: 'caused_by', label: 'Caused by', link_type: 'caused_by' as const, reversed: false },
  { key: 'duplicate_of', label: 'Duplicate of', link_type: 'duplicate_of' as const, reversed: false },
] as const

function getLabel(link: TicketLink, viewedTicketId: string): string {
  const isSource = link.source_id === viewedTicketId
  return LABELS[link.link_type][isSource ? 'asSource' : 'asTarget']
}

// What one pass of "Resolve all children" did, for the report under the list.
interface ResolveChildrenReport {
  total: number
  resolved: number
  already: number
  refused: { id: string; label: string; reason: string }[]
}

export function LinkedTicketsPanel({ ticketId }: LinkedTicketsPanelProps) {
  const qc = useQueryClient()
  const [showForm, setShowForm] = useState(false)
  const [selectedRelation, setSelectedRelation] = useState<string>('related_to')
  const [searchInput, setSearchInput] = useState('')
  const [selectedTicket, setSelectedTicket] = useState<Ticket | null>(null)
  const [error, setError] = useState('')
  const pickerRef = useRef<HTMLDivElement>(null)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [resolveAsResolve, setResolveAsResolve] = useState(false)
  const [resolutionNotes, setResolutionNotes] = useState<string | null>(null)
  const [showResolveChildren, setShowResolveChildren] = useState(false)
  const [childNotes, setChildNotes] = useState('')
  const [childReport, setChildReport] = useState<ResolveChildrenReport | null>(null)

  // Fetch existing links
  const linksQuery = useQuery({
    queryKey: ['links', ticketId],
    queryFn: () => listLinks(ticketId),
  })
  const { data: links = [] } = linksQuery

  // Fetch the other end of each link
  const otherIds = useMemo(
    () => [...new Set(links.map(l => l.source_id === ticketId ? l.target_id : l.source_id))],
    [links, ticketId]
  )

  const otherTickets = useQueries({
    queries: otherIds.map(id => ({
      queryKey: ['ticket', id],
      queryFn: () => getTicket(id),
      retry: false,
    })),
  })

  // Build a map of ticket id to ticket data or error
  const otherTicketMap = new Map<string, { ticket: Ticket } | { error: true }>()
  otherIds.forEach((id, idx) => {
    const query = otherTickets[idx]
    if (query.data) {
      otherTicketMap.set(id, { ticket: query.data })
    } else if (query.isError) {
      otherTicketMap.set(id, { error: true })
    }
  })

  // Debounced search for ticket picker
  const [debouncedSearch, setDebouncedSearch] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSearch(searchInput), 300)
    return () => clearTimeout(timer)
  }, [searchInput])

  const { data: suggestions = [] } = useQuery({
    queryKey: ['search-tickets', debouncedSearch],
    queryFn: () => listTickets({ q: debouncedSearch, limit: 8 }),
    // The server refuses a letter on its own, with or without punctuation.
    enabled: debouncedSearch.trim().length >= 2 && !isLoneLetter(debouncedSearch),
  })

  // Filter out viewed ticket and already-linked tickets
  const linkedIds = new Set([ticketId, ...links.flatMap(l => [l.source_id, l.target_id])])
  const filteredSuggestions = suggestions.filter(t => !linkedIds.has(t.id))


  // Close picker on outside click
  useEffect(() => {
    function handle(e: MouseEvent) {
      if (pickerRef.current && !pickerRef.current.contains(e.target as Node)) {
        setPickerOpen(false)
      }
    }
    document.addEventListener('mousedown', handle)
    return () => document.removeEventListener('mousedown', handle)
  }, [])

  const addMutation = useMutation({
    mutationFn: async () => {
      if (!selectedTicket) throw new Error('No ticket selected')
      const opt = RELATION_OPTIONS.find(o => o.key === selectedRelation)
      if (!opt) throw new Error('Invalid relation')

      const [source, target] = opt.reversed ? [selectedTicket.id, ticketId] : [ticketId, selectedTicket.id]

      if (resolveAsResolve && opt.link_type === 'duplicate_of') {
        // Resolve as duplicate with custom or default notes
        const notes = resolutionNotes ?? duplicateResolutionNotes(selectedTicket.tracking_number)
        await addDuplicateLinkAndResolve(source, target, notes)
      } else {
        // Just add the link
        await addLink(source, target, opt.link_type)
      }
    },
    onSuccess: async () => {
      setSearchInput('')
      setSelectedTicket(null)
      setSelectedRelation('related_to')
      setResolveAsResolve(false)
      setResolutionNotes(null)
      setShowForm(false)
      setError('')
      qc.invalidateQueries({ queryKey: ['links', ticketId] })
      qc.invalidateQueries({ queryKey: ['ticket', ticketId] })
      qc.invalidateQueries({ queryKey: ['statusHistory', ticketId] })
      if (selectedTicket) {
        qc.invalidateQueries({ queryKey: ['links', selectedTicket.id] })
      }
    },
    onError: (err) => setError(extractError(err)),
  })

  // The children are the targets of the parent_child links this ticket is the
  // SOURCE of; on the other end of the same link type it is the child. Only the
  // links the server sent count: for a staff member under ticket scope it leaves
  // out a link whose other end they may not open (ticket.LinksFor), so a hidden
  // child is not counted, named, read or resolved here.
  const childIds = links
    .filter(l => l.link_type === 'parent_child' && l.source_id === ticketId)
    .map(l => l.target_id)

  // How many of them are still open, for the confirm button: "Resolve 3
  // children" when two would be skipped would be a lie. Read from what the
  // panel has already loaded (each child's ticket and the status list); a child
  // that has not loaded or cannot be read counts as open, because the loop will
  // try it and report the refusal.
  const { data: statuses = [] } = useQuery({ queryKey: ['statuses'], queryFn: listStatuses })
  const doneStatusIds = new Set(statuses.filter(s => s.name === 'Resolved' || s.name === 'Closed').map(s => s.id))
  const openChildCount = childIds.filter(id => {
    const other = otherTicketMap.get(id)
    return !(other && 'ticket' in other && doneStatusIds.has(other.ticket.status_id))
  }).length

  // Which of the children have children of their own. Only direct children are
  // resolved; this is read, and only once the form is open, so the notice can
  // say what is being left alone. One read of GET /tickets/{id}/links per
  // direct child (the same query the child's own page uses, so it is shared
  // with the cache), nothing below the children. A child whose links cannot be
  // read gets no notice: the page cannot say what it does not know.
  const childLinkQueries = useQueries({
    queries: childIds.map(id => ({
      queryKey: ['links', id],
      queryFn: () => listLinks(id),
      enabled: showResolveChildren,
      retry: false,
    })),
  })
  const parentChildIds = childIds.filter((id, i) =>
    childLinkQueries[i]?.data?.some(l => l.link_type === 'parent_child' && l.source_id === id),
  )
  const parentChildLabels = parentChildIds.map(id => {
    const other = otherTicketMap.get(id)
    return other && 'ticket' in other ? other.ticket.tracking_number : id
  })

  // One child at a time through the ordinary Resolve, so the closed-ticket
  // rules, the per-ticket audit, notifications and SLA all apply; there is no
  // bulk endpoint. Each child is read fresh first: a child that is already
  // Resolved or Closed is skipped, because a second Resolve with different
  // notes overwrites the notes it has (#225). A refusal does not stop the loop
  // (the bulk status change on the ticket list reports the same way).
  const resolveChildrenMutation = useMutation({
    mutationFn: async (notes: string): Promise<ResolveChildrenReport> => {
      const statuses = await qc.fetchQuery({ queryKey: ['statuses'], queryFn: listStatuses })
      const done = new Set(statuses.filter(s => s.name === 'Resolved' || s.name === 'Closed').map(s => s.id))
      const report: ResolveChildrenReport = { total: childIds.length, resolved: 0, already: 0, refused: [] }
      for (const id of childIds) {
        let label = id
        try {
          const child = await getTicket(id)
          label = child.tracking_number
          if (done.has(child.status_id)) {
            report.already++
            continue
          }
          await resolveTicket(id, notes)
          report.resolved++
        } catch (err) {
          report.refused.push({ id, label, reason: extractError(err) })
        }
      }
      return report
    },
    onSuccess: (report) => {
      setChildReport(report)
      if (report.refused.length === 0) {
        setShowResolveChildren(false)
        setChildNotes('')
      }
      qc.invalidateQueries({ queryKey: ['tickets'] })
      for (const id of childIds) {
        qc.invalidateQueries({ queryKey: ['ticket', id] })
        qc.invalidateQueries({ queryKey: ['statusHistory', id] })
        qc.invalidateQueries({ queryKey: ['ticketAudit', id] })
      }
    },
    onError: (err) => {
      setChildReport(null)
      setError(extractError(err))
    },
  })

  const removeMutation = useMutation({
    mutationFn: (link: TicketLink) => removeLink(link.source_id, link.target_id, link.link_type),
    onSuccess: (_, link) => {
      setError('')
      qc.invalidateQueries({ queryKey: ['links', ticketId] })
      // Invalidate the other end's links too
      const otherId = link.source_id === ticketId ? link.target_id : link.source_id
      qc.invalidateQueries({ queryKey: ['links', otherId] })
    },
    // Without this, removal failed silently: the button just re-enabled with
    // no feedback. The most common cause is the link's source being outside
    // the viewer's scope — DELETE is gated on the source ticket, which is not
    // necessarily the ticket being viewed. See #193.
    onError: (err) => setError(extractError(err)),
  })

  // Handle Enter key for jump-to-ticket
  const handleSearchKeyDown = async (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      const q = searchInput.trim()
      if (!q) return
      try {
        const ticket = await getTicket(q)
        if (linkedIds.has(ticket.id)) {
          setError('This ticket is already linked')
          return
        }
        setSelectedTicket(ticket)
        setSearchInput('')
        setPickerOpen(false)
      } catch {
        setError(`No ticket matches "${q}"`)
      }
    }
  }

  // Sort links by label then tracking number
  const sortedLinks = [...links].sort((a, b) => {
    const labelA = getLabel(a, ticketId)
    const labelB = getLabel(b, ticketId)
    if (labelA !== labelB) return labelA.localeCompare(labelB)
    const idA = a.source_id === ticketId ? a.target_id : a.source_id
    const idB = b.source_id === ticketId ? b.target_id : b.source_id
    const ticketA = otherTicketMap.get(idA)
    const ticketB = otherTicketMap.get(idB)
    if (ticketA && 'ticket' in ticketA && ticketB && 'ticket' in ticketB) {
      return ticketA.ticket.tracking_number.localeCompare(ticketB.ticket.tracking_number)
    }
    return 0
  })

  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between">
          <CardTitle className="text-xs font-semibold uppercase tracking-wider text-fg-faint">
            Linked Tickets
          </CardTitle>
          <div className="flex flex-wrap items-center justify-end gap-x-1">
            {childIds.length > 0 && !showResolveChildren && (
              <button
                className="min-h-6 rounded px-2 py-1 text-xs text-link hover:underline"
                onClick={() => { setShowResolveChildren(true); setChildReport(null); setError('') }}
              >
                Resolve all children
              </button>
            )}
            {!showForm && (
              <button
                className="min-h-6 rounded px-2 py-1 text-xs text-link hover:underline"
                onClick={() => setShowForm(true)}
              >
                Add link
              </button>
            )}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {/* List */}
        <div className="space-y-2">
          <QueryError query={linksQuery} what="the links" />
          {sortedLinks.length === 0 && !showForm && linksQuery.isSuccess && (
            <p className="text-xs text-fg-faint">No linked tickets</p>
          )}
          {sortedLinks.map(link => {
            const otherId = link.source_id === ticketId ? link.target_id : link.source_id
            const other = otherTicketMap.get(otherId)
            const label = getLabel(link, ticketId)

            return (
              <div key={`${link.source_id}-${link.target_id}-${link.link_type}`} className="flex items-center gap-2 text-xs">
                <Badge variant="secondary" className="text-[10px] shrink-0">{label}</Badge>
                <div className="flex-1 min-w-0">
                  {other && 'ticket' in other ? (
                    <Link
                      to="/tickets/$id"
                      params={{ id: other.ticket.id }}
                      className="flex min-h-6 min-w-0 items-center"
                    >
                      <span className="block truncate text-xs font-medium text-link hover:underline" title={`${other.ticket.tracking_number} · ${other.ticket.subject}`}>
                        {other.ticket.tracking_number} · {other.ticket.subject}
                      </span>
                    </Link>
                  ) : (
                    <span className="text-xs text-fg-faint">Ticket not visible to you</span>
                  )}
                </div>
                <button
                  onClick={() => removeMutation.mutate(link)}
                  disabled={removeMutation.isPending}
                  className="flex h-6 w-6 shrink-0 items-center justify-center text-fg-faint hover:text-fg-muted"
                  aria-label={
                    other && 'ticket' in other
                      ? `Remove link to ${other.ticket.tracking_number}`
                      : 'Remove link'
                  }
                >
                  <XIcon className="h-3 w-3" />
                </button>
              </div>
            )
          })}
        </div>

        {/* Errors from removing a link surface here even when the add form is
            closed, since removal is available whenever a link is listed. */}
        {error && <p className="text-xs text-danger-fg">{error}</p>}

        {/* Resolve all children: the notes are asked for once and every child
            gets the same ones. */}
        {showResolveChildren && (
          <div className="space-y-2 pt-2 border-t">
            <label htmlFor="child-resolution-notes" className="text-xs text-fg-faint block">
              Resolution notes for all children
            </label>
            <textarea
              id="child-resolution-notes"
              value={childNotes}
              onChange={(e) => setChildNotes(e.target.value)}
              rows={3}
              placeholder="Notes recorded on every child that is not already resolved"
              className="w-full rounded-md border border-border bg-background px-3 py-2 text-xs text-fg placeholder:text-fg-faint focus:border-ring focus:outline-none focus:ring-1 focus:ring-ring"
            />
            {openChildCount === 0 ? (
              <p className="text-xs text-fg-faint">All children are already resolved.</p>
            ) : (
              <p className="text-xs text-fg-faint">
                {`${openChildCount} open ${openChildCount === 1 ? 'child' : 'children'} will be resolved`}
                {childIds.length > openChildCount &&
                  ` (${childIds.length - openChildCount} already resolved or closed ${childIds.length - openChildCount === 1 ? 'is' : 'are'} skipped)`}
                .
              </p>
            )}
            {parentChildIds.length > 0 && (
              <p className="text-xs text-warning-fg">
                {`${parentChildIds.length} of these children ${parentChildIds.length === 1 ? 'has' : 'have'} children of their own`}
                {parentChildIds.length <= 5 && ` (${parentChildLabels.join(', ')})`}
                {'; resolve those from their own ticket.'}
              </p>
            )}
            <div className="flex gap-2">
              <Button
                size="sm"
                className="h-7 text-xs"
                onClick={() => resolveChildrenMutation.mutate(childNotes.trim())}
                disabled={!childNotes.trim() || openChildCount === 0 || resolveChildrenMutation.isPending}
              >
                {resolveChildrenMutation.isPending
                  ? 'Resolving…'
                  : `Resolve ${openChildCount} ${openChildCount === 1 ? 'child' : 'children'}`}
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                disabled={resolveChildrenMutation.isPending}
                onClick={() => { setShowResolveChildren(false); setChildNotes(''); setChildReport(null) }}
              >
                Cancel
              </Button>
            </div>
          </div>
        )}

        {childReport && (
          <div
            role={childReport.refused.length > 0 ? 'alert' : 'status'}
            className={`text-xs ${childReport.refused.length > 0 ? 'text-danger-fg' : 'text-success-fg'}`}
          >
            <p>
              {`${childReport.resolved} of ${childReport.total} resolved`}
              {childReport.already > 0 && `, ${childReport.already} already resolved`}
              {childReport.refused.length > 0 && `, ${childReport.refused.length} refused:`}
            </p>
            {childReport.refused.length > 0 && (
              <ul className="list-disc pl-4">
                {childReport.refused.map(r => (
                  <li key={r.id}>{r.label}: {r.reason}</li>
                ))}
              </ul>
            )}
          </div>
        )}

        {/* Add form */}
        {showForm && (
          <div className="space-y-2 pt-2 border-t">
            {/* Relation select */}
            <div>
              <label htmlFor="relation-select" className="text-xs text-fg-faint block mb-1">Relation</label>
              <Select
                id="relation-select"
                className="h-8 text-xs w-full"
                value={selectedRelation}
                onChange={(e) => {
                  setSelectedRelation(e.target.value)
                  // Reset resolve checkbox when relation changes
                  setResolveAsResolve(false)
                  setResolutionNotes(null)
                }}
              >
                {RELATION_OPTIONS.map(opt => (
                  <option key={opt.key} value={opt.key}>
                    {opt.label}
                  </option>
                ))}
              </Select>
            </div>

            {/* Ticket picker */}
            <div>
              <label htmlFor="ticket-search-input" className="text-xs text-fg-faint block mb-1">Ticket</label>
              <div ref={pickerRef} className="relative">
                {selectedTicket ? (
                  <div className="flex items-center gap-2 text-xs">
                    <span className="bg-selected-strong text-selected-fg rounded-full px-2 py-0.5">
                      {selectedTicket.tracking_number} · {selectedTicket.subject}
                    </span>
                    <button
                      onClick={() => {
                        setSelectedTicket(null)
                        setResolveAsResolve(false)
                        setResolutionNotes(null)
                      }}
                      className="text-fg-faint hover:text-fg-muted"
                      aria-label="Clear ticket"
                    >
                      <XIcon className="h-3 w-3" />
                    </button>
                  </div>
                ) : (
                  <>
                    <input
                      id="ticket-search-input"
                      type="text"
                      value={searchInput}
                      onChange={(e) => {
                        setSearchInput(e.target.value)
                        setPickerOpen(true)
                        setError('')
                      }}
                      onFocus={() => setPickerOpen(true)}
                      onKeyDown={handleSearchKeyDown}
                      placeholder="Tracking number or subject…"
                      className="h-8 w-full rounded-md border border-border bg-background px-3 text-xs text-fg placeholder:text-fg-faint focus:border-ring focus:outline-none focus:ring-1 focus:ring-ring"
                    />

                    {/* Suggestions dropdown */}
                    {pickerOpen && filteredSuggestions.length > 0 && (
                      <ul className="absolute z-10 mt-1 w-full rounded-md border bg-popover py-1 shadow-lg text-xs">
                        {filteredSuggestions.map(t => (
                          <li key={t.id}>
                            <button
                              type="button"
                              className="w-full px-3 py-1.5 text-left text-fg-soft wrap-anywhere hover:bg-selected focus-visible:bg-selected focus-visible:outline-none"
                              onClick={() => {
                                setSelectedTicket(t)
                                setSearchInput('')
                                setPickerOpen(false)
                                // Deliberately no resolutionNotes reset here: when it's null
                                // (not yet edited), the textarea already re-derives the default
                                // template from the newly selected ticket below; when it's a
                                // string (edited), it must survive the target change untouched.
                              }}
                            >
                              {t.tracking_number} · {t.subject}
                            </button>
                          </li>
                        ))}
                      </ul>
                    )}

                    {/* "No matches" message */}
                    {pickerOpen && searchInput.trim() && filteredSuggestions.length === 0 && (
                      <div className="absolute z-10 mt-1 w-full rounded-md border bg-popover px-3 py-2 shadow-lg text-xs text-fg-faint">
                        No tickets match "{searchInput.trim()}"
                      </div>
                    )}
                  </>
                )}
              </div>
            </div>

            {/* Resolve as duplicate checkbox - only for duplicate_of relation */}
            {selectedRelation === 'duplicate_of' && selectedTicket && (
              <div className="space-y-2 pt-2 border-t">
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={resolveAsResolve}
                    onChange={(e) => {
                      setResolveAsResolve(e.target.checked)
                      if (e.target.checked && resolutionNotes === null) {
                        // Set default notes when checkbox is checked, but preserve edits
                        setResolutionNotes(duplicateResolutionNotes(selectedTicket.tracking_number))
                      }
                    }}
                    className="w-4 h-4"
                  />
                  <span className="text-xs text-fg-soft">Also resolve this ticket as a duplicate</span>
                </label>

                {/* Resolution notes textarea - only when resolve is checked */}
                {resolveAsResolve && (
                  <div>
                    <label htmlFor="resolution-notes" className="text-xs text-fg-faint block mb-1">Resolution notes</label>
                    <textarea
                      id="resolution-notes"
                      value={resolutionNotes ?? duplicateResolutionNotes(selectedTicket.tracking_number)}
                      onChange={(e) => setResolutionNotes(e.target.value)}
                      rows={3}
                      placeholder="Notes explaining why this is a duplicate"
                      className="w-full rounded-md border border-border bg-background px-3 py-2 text-xs text-fg placeholder:text-fg-faint focus:border-ring focus:outline-none focus:ring-1 focus:ring-ring"
                    />
                  </div>
                )}
              </div>
            )}

            {/* Buttons */}
            <div className="flex gap-2 pt-1">
              <Button
                size="sm"
                className="h-7 text-xs"
                onClick={() => addMutation.mutate()}
                disabled={!selectedTicket || addMutation.isPending}
              >
                {addMutation.isPending ? 'Linking…' : 'Link'}
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                onClick={() => {
                  setShowForm(false)
                  setSearchInput('')
                  setSelectedTicket(null)
                  setSelectedRelation('related_to')
                  // Reset explicitly rather than relying on the relation-select
                  // onChange handler to do it: that only fires on a change AWAY
                  // from duplicate_of, so Cancel while duplicate_of is still
                  // selected left both fields stale for the next add attempt.
                  // See #201.
                  setResolveAsResolve(false)
                  setResolutionNotes(null)
                  setError('')
                }}
              >
                Cancel
              </Button>
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
