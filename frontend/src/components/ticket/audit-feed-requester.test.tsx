import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { AuditFeed } from './AuditFeed'

// #857: a requester_changed entry carries the old and new requester as ids and
// kinds. The feed says "Requester changed", and the names come from the
// server's names map, which masks a requester's name while the mask is on.

afterEach(() => vi.restoreAllMocks())

const ENTRY = {
  id: 'a1',
  action: 'requester_changed',
  actor_id: 'u-sam',
  actor_name: 'Sam Staff',
  created_at: '2026-12-17T10:00:00Z',
  before: { reporter_user_id: 'u-old', requester_kind: 'account' },
  after: { reporter_user_id: 'u-new', requester_kind: 'account' },
}

function serve(entry: unknown) {
  vi.spyOn(api, 'get').mockResolvedValue({ data: [entry] } as never)
}

describe('requester_changed in the activity feed', () => {
  it('is labelled Requester changed, by the staff member who made it, with the new name in the diff', async () => {
    serve({
      ...ENTRY,
      names: { 'u-old': { name: 'Requester', masked: true }, 'u-new': { name: 'Ada Lovelace' } },
    })
    renderWithQuery(<AuditFeed ticketId="t1" />)

    expect(await screen.findByText('Requester changed')).toBeTruthy()
    expect(screen.getByText('Sam Staff')).toBeTruthy()
    expect(screen.getByText('Ada Lovelace')).toBeTruthy()
    // The old requester is masked by default, as in every other feed entry.
    expect(screen.getByText('Requester (name hidden)')).toBeTruthy()
  })

  it('shows the ids as they are when the server sends no names for them', async () => {
    serve({ ...ENTRY, after: { reporter_user_id: 'u-new', requester_kind: 'guest' } })
    renderWithQuery(<AuditFeed ticketId="t1" />)

    expect(await screen.findByText('Requester changed')).toBeTruthy()
    expect(screen.getByText(/^: u-old → u-new$/)).toBeTruthy()
    expect(screen.getByText(/^: account → guest$/)).toBeTruthy()
  })
})
