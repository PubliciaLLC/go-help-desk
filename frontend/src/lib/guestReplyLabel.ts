import type { GuestReplySide } from '@/api/guest'

// What a reply's side reads as on a link. The server says the side from this
// viewer's seat, so "You" is only ever the viewer's own words.
export function guestReplyLabel(side: GuestReplySide): string {
  switch (side) {
    case 'you':
      return 'You'
    case 'requester':
      return 'The requester'
    case 'copy':
      return 'Another copy recipient'
    case 'support':
      return 'Support'
  }
}

