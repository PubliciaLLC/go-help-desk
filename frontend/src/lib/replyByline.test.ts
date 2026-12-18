import { describe, expect, it } from 'vitest'
import type { Reply } from '@/api/types'
import { replyByline } from './replyByline'

// R3: the byline of a reply says who wrote it. A copy recipient's reply is
// labelled by the copy: the address for staff, "You" when the viewer is that
// copy, "Another copy recipient" for the others when the viewer is a copy, and
// "Copy recipient" for the others when the viewer is a requester. The account name goes first
// when the copy has one. A guest's reply keeps the old names.

function reply(over: Partial<Reply>): Reply {
  return { id: 'r', body: 'b', body_format: 'plain', created_at: '2026-09-21T10:00:00Z', ...over }
}

describe('replyByline', () => {
  it('labels a guest reply on the staff view "Customer", and a reply with no name "Unknown user" when an account wrote it', () => {
    expect(replyByline(reply({}), false)).toBe('Customer')
    expect(replyByline(reply({ author_id: 'u-1' }), false)).toBe('Unknown user')
    expect(replyByline(reply({ author_id: 'u-1', author_name: 'Sam Staff' }), false)).toBe('Sam Staff')
  })

  it('gives staff the copy\'s address, and the account name beside it when there is one', () => {
    expect(replyByline(reply({ copy_recipient: { email: 'two@test.local' } }), false)).toBe('Copy recipient (two@test.local)')
    expect(
      replyByline(reply({ author_name: 'Cora Copy', copy_recipient: { email: 'cora@test.local' } }), false),
    ).toBe('Cora Copy · Copy recipient (cora@test.local)')
  })

  it('gives "You" for the copy who wrote it, to every viewer', () => {
    expect(replyByline(reply({ author_name: 'Cora Copy', copy_recipient: { self: true } }), false)).toBe('Cora Copy · You')
    expect(replyByline(reply({ author_name: 'Cora Copy', copy_recipient: { self: true } }), true)).toBe('Cora Copy · You')
  })

  it('gives a requester "Copy recipient" for another copy, since the requester is not a copy', () => {
    expect(replyByline(reply({ author_name: 'Other Person', copy_recipient: { self: false } }), false)).toBe(
      'Other Person · Copy recipient',
    )
  })

  it('gives a copy viewer "Another copy recipient" for the other copies', () => {
    expect(replyByline(reply({ author_name: 'Other Person', copy_recipient: { self: false } }), true)).toBe(
      'Other Person · Another copy recipient',
    )
  })

  it('never shows the server\'s stand-in name for a guest copy, which has no account', () => {
    expect(replyByline(reply({ author_name: 'Unknown user', copy_recipient: { self: false } }), false)).toBe(
      'Copy recipient',
    )
    expect(replyByline(reply({ author_name: 'Unknown user', copy_recipient: { self: false } }), true)).toBe(
      'Another copy recipient',
    )
    expect(replyByline(reply({ author_name: 'Unknown user', copy_recipient: { self: true } }), false)).toBe('You')
  })
})
