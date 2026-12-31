// The page-level cases are in pages/guest-cc-link.test.tsx; these are the two
// states that are easier to reach on the component alone.
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { removeGuestCC } from '@/api/guest'
import { renderWithQuery } from '@/test/render'
import { GuestCopies } from './GuestCopies'

vi.mock('@/api/guest', () => ({ addGuestCC: vi.fn(), removeGuestCC: vi.fn() }))

beforeEach(() => vi.resetAllMocks())

describe('GuestCopies', () => {
  it('draws nothing on a closed ticket with nobody in copy', () => {
    const { container } = renderWithQuery(<GuestCopies token="t" copies={[]} closed />)
    expect(container.innerHTML).toBe('')
  })

  it('shows the server\'s reason when a removal is refused', async () => {
    vi.mocked(removeGuestCC).mockRejectedValue(Object.assign(new Error('refused'), {
      isAxiosError: true, response: { status: 429, data: { error: { code: 'rate_limited', message: 'try again later' } } },
    }))
    renderWithQuery(<GuestCopies token="t" copies={[{ id: 'cc-1', email: 'a@example.com', removable: true }]} closed={false} />)

    await userEvent.setup().click(screen.getByRole('button', { name: 'Remove a@example.com' }))
    expect((await screen.findByRole('alert')).textContent).toBe('try again later')
  })
})
