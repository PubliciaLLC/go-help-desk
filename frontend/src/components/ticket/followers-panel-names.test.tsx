import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { FollowersPanel } from './FollowersPanel'

// A follower is named from the followers list. The staff list names staff and
// whoever holds a ticket, and no other requester (1.3.0), so a follower the panel
// has to name, such as a requester who followed a ticket before they were moved
// out of staff, is not necessarily in it.

const TICKET = 'tkt-1'
const FORMER = { user_id: 'u-former', display_name: 'Frankie Former', created_at: '2026-10-01T09:00:00Z' }

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-me', email: 'sam@example.com', display_name: 'Sam Staff', role: 'staff',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => vi.restoreAllMocks())

describe('FollowersPanel: names', () => {
  it('names a removed follower from the followers list, not from the staff list', async () => {
    let followers: unknown[] = [FORMER]
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === `/tickets/${TICKET}/followers`) return Promise.resolve({ data: followers })
      if (url === '/staff') return Promise.resolve({ data: [{ id: 'u-me', display_name: 'Sam Staff', assignable: true }] })
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    vi.spyOn(api, 'delete').mockResolvedValue({ status: 204 } as never)
    renderWithQuery(<FollowersPanel ticketId={TICKET} />)

    await userEvent.click(await screen.findByRole('button', { name: 'Remove Frankie Former as a follower' }))
    followers = []
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Removed Frankie Former as a follower'))
  })
})
