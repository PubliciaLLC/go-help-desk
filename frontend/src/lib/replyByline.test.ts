import { describe, expect, it } from 'vitest'
import type { Reply } from '@/api/types'
import { replyByline } from './replyByline'

// R3: the byline of a reply says who wrote it. A copy recipient's reply is
// labelled by the copy: the address for staff, "You" when the viewer is that
// copy, "Another copy recipient" for the others. The account name goes first
// when the copy has one. A guest's reply keeps the old names.

function reply(over: Partial<Reply>): Reply {
  return { id: 'r', body: 'b', body_format: 'plain', created_at: '2026-09-21T10:00:00Z', ...over }
}

describe('replyByline', () => {
  it('labels a guest reply on the staff view "Customer", and a reply with no name "Unknown user" when an account wrote it', () => {
    expect(replyByline(reply({}))).toBe('Customer')
    expect(replyByline(reply({ author_id: 'u-1' }))).toBe('Unknown user')
    expect(replyByline(reply({ author_id: 'u-1', author_name: 'Sam Staff' }))).toBe('Sam Staff')
  })

  it('gives staff the copy\'s address, and the account name beside it when there is one', () => {
    expect(replyByline(reply({ copy_recipient: { email: 'two@test.local' } }))).toBe('Copy recipient (two@test.local)')
    expect(
      replyByline(reply({ author_name: 'Cora Copy', copy_recipient: { email: 'cora@test.local' } })),
    ).toBe('Cora Copy · Copy recipient (cora@test.local)')
  })

  it('gives a requester "You" for the copy who wrote it, and "Another copy recipient" for the others', () => {
    expect(replyByline(reply({ author_name: 'Cora Copy', copy_recipient: { self: true } }))).toBe('Cora Copy · You')
    expect(replyByline(reply({ author_name: 'Other Person', copy_recipient: { self: false } }))).toBe(
      'Other Person · Another copy recipient',
    )
  })

  it('never shows the server\'s stand-in name for a guest copy, which has no account', () => {
    expect(replyByline(reply({ author_name: 'Unknown user', copy_recipient: { self: false } }))).toBe(
      'Another copy recipient',
    )
    expect(replyByline(reply({ author_name: 'Unknown user', copy_recipient: { self: true } }))).toBe('You')
  })
})
