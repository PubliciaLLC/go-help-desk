import type { Ticket } from '@/api/types'

// Whether the ticket has been resolved at least once (#603): resolved or closed
// now, or reopened since (a reopen clears both stamps and never the count). It is
// the server's own rule (Ticket.EverResolved), used only to say what the server
// will refuse for a field locked once resolved; the server decides.
export function everResolved(t: Pick<Ticket, 'resolved_at' | 'closed_at' | 'reopen_count'>) {
  return !!t.resolved_at || !!t.closed_at || (t.reopen_count ?? 0) > 0
}
