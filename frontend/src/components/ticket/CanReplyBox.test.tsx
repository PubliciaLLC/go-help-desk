import { describe, expect, it, vi, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import axe from 'axe-core'
import { CopiedOnCard } from './CopiedOnCard'

// WP-22: the "Can reply" box on the staff add form. Unticked by default, with
// the help text, and it is sent only as a staff choice (the requester side
// never sends it).

const TICKET_ID = 'tkt-1'

afterEach(() => vi.restoreAllMocks())

function serve() {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === `/tickets/${TICKET_ID}/ccs`) {
      return Promise.resolve({ data: { ccs: [], total: 0 } })
    }
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the Can reply box', () => {
  it('is unticked by default and says who it applies to', async () => {
    serve()
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    const box = await screen.findByRole('checkbox', { name: 'Can reply' })
    expect((box as HTMLInputElement).checked).toBe(false)
    expect(
      screen.getByText(
        'People without an account can read the conversation. Tick to let them reply and attach files too. Ignored for people who have an account.',
      ),
    ).toBeTruthy()
  })

  it('sends can_reply only as the staff choice in the add', async () => {
    serve()
    const post = vi.spyOn(api, 'post').mockResolvedValue({ data: { ccs: [], total: 0 } })
    renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    await userEvent.type(await screen.findByRole('textbox', { name: /add/i }), 'new@customer.example')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Can reply' }))
    await userEvent.click(screen.getByRole('button', { name: /^add$/i }))

    await waitFor(() =>
      expect(post).toHaveBeenCalledWith(`/tickets/${TICKET_ID}/ccs`, {
        emails: ['new@customer.example'],
        can_reply: true,
      }),
    )
  })
})

// G7 r1 (S4.3): the box has an axe check, as WP-22 names.
describe('the Can reply box, accessibility', () => {
  it('has no axe violations', async () => {
    serve()
    const { container } = renderWithQuery(<CopiedOnCard ticketId={TICKET_ID} view="staff" />)

    await screen.findByRole('checkbox', { name: 'Can reply' })
    const result = await axe.run(container)
    expect(result.violations).toEqual([])
  })
})
