import type { SiteConfig } from '@/api/admin'

// Who may add copy recipients on this page (S6, the owner's ruling). Staff may,
// whenever copy recipients are on. A requester may only where the guest position
// is not Off: Off is no guest submission and no guest copies, and there the
// server refuses a requester's add and a create with copies. The field is hidden
// rather than shown and refused, so the page does not offer what the server
// will not take. The same answer for a requester is whether a copy can reach a
// ticket at all, so the list's "Copied to me" picker uses it too. Absent switches read as off, as the server reads them.
export function mayAddCopies(site: SiteConfig | undefined, isStaffOrAdmin: boolean): boolean {
  if (site?.ticket_cc_enabled !== true) return false
  if (isStaffOrAdmin) return true
  return site.guest_submission_enabled === true || site.guest_cc_enabled === true
}
