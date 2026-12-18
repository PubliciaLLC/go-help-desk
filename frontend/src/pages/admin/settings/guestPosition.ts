// The three guest positions (design 3.2). Two stored keys make one choice:
// guest_submission_enabled (the public form, which implies copy links) and
// guest_cc_enabled (copy recipients only). Shared by the Guest Access section
// and the post-upgrade wizard, so both read and write the pair the same way.

export type GuestPosition = 'off' | 'cc' | 'submission'

type Read = (key: string) => unknown

/** The position the pair of stored (or drafted) values describes. */
export function guestPositionOf(read: Read): GuestPosition {
  if (read('guest_submission_enabled') === true) return 'submission'
  if (read('guest_cc_enabled') === true) return 'cc'
  return 'off'
}

/** Whether guest links of some kind are allowed: the uploads and the link
 *  controls depend on this, not on submission alone. */
export function guestLinksAllowed(read: Read): boolean {
  return read('guest_submission_enabled') === true || read('guest_cc_enabled') === true
}

/** The keys a choice writes. Submission leaves guest_cc_enabled alone. */
export function guestPositionWrites(p: GuestPosition): Record<string, boolean> {
  switch (p) {
    case 'off':
      return { guest_submission_enabled: false, guest_cc_enabled: false }
    case 'cc':
      return { guest_submission_enabled: false, guest_cc_enabled: true }
    case 'submission':
      return { guest_submission_enabled: true }
  }
}
