import type { Reply } from '@/api/types'

// The name the server gives a requester for an author with no name to give. For a
// guest copy it is the only name, so it is not shown beside the copy's label.
const UNKNOWN_USER = 'Unknown user'

// replyByline is who wrote a reply, as the ticket page shows it. A reply a copy
// recipient wrote is labelled by the copy: staff are given its address, and a
// requester is told only whether the copy is the viewer. The account name, when
// the copy has one, goes first.
export function replyByline(r: Reply): string {
  const cr = r.copy_recipient
  if (!cr) {
    return r.author_name || (r.author_id ? UNKNOWN_USER : 'Customer')
  }
  const name = r.author_name && r.author_name !== UNKNOWN_USER ? r.author_name : ''
  let copy: string
  if (cr.email) {
    copy = `Copy recipient (${cr.email})`
  } else {
    copy = cr.self ? 'You' : 'Another copy recipient'
  }
  return name ? `${name} · ${copy}` : copy
}
