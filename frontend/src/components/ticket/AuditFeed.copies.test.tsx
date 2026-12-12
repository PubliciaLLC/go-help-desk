import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { AuditFeed } from './AuditFeed'

// WP-22: the copy actions read as plain words in the activity feed. The entries
// hold ids and counts only (no address), so the label is all the feed needs.

afterEach(() => vi.restoreAllMocks())

describe('the activity feed, for copy recipients', () => {
  it('labels cc_added, cc_removed and cc_access_changed', async () => {
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/tickets/tkt-1/audit') {
        return Promise.resolve({
          data: [
            { id: 'a1', action: 'cc_added', actor_name: 'Sam', created_at: '2026-10-01T09:00:00Z' },
            { id: 'a2', action: 'cc_removed', actor_name: 'Sam', created_at: '2026-10-01T10:00:00Z' },
            { id: 'a3', action: 'cc_access_changed', actor_name: 'Sam', created_at: '2026-10-01T11:00:00Z' },
          ],
        })
      }
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)

    renderWithQuery(<AuditFeed ticketId="tkt-1" />)

    expect(await screen.findByText('Copy added')).toBeTruthy()
    expect(screen.getByText('Copy removed')).toBeTruthy()
    expect(screen.getByText('Copy access changed')).toBeTruthy()
  })
})
