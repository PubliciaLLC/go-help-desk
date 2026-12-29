import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// The guest radio group on System -> Guest Access (design 3.2): one choice of
// three positions, derived from guest_submission_enabled and guest_cc_enabled,
// and written as a pair of keys. Off writes both false; Copy recipients only
// writes submission false and guest_cc true; Guest submission writes
// submission true and leaves guest_cc alone.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { GuestAccessSettingsPage } from '../GuestAccessSettingsPage'

const GROUP = 'Guests (people without an account)'

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => vi.restoreAllMocks())

async function renderAt(settings: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: settings })
    if (url === '/admin/security-warnings') {
      return Promise.resolve({ data: { insecure_secrets: [], email: { enabled: true, missing: [] } } })
    }
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as any)
  const page = renderWithQuery(<GuestAccessSettingsPage />)
  await screen.findByRole('heading', { name: 'Guest Access' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
  return { patch, container: page.container }
}

const radio = (name: string) => screen.getByRole('radio', { name }) as HTMLInputElement
const save = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!

describe('SubmissionsSection.positions', () => {
  it.each([
    ['nothing stored', {}, 'Off'],
    ['copy recipients only stored', { guest_cc_enabled: true }, 'Copy recipients only'],
    ['guest submission stored', { guest_submission_enabled: true }, 'Guest submission'],
    ['both stored', { guest_submission_enabled: true, guest_cc_enabled: true }, 'Guest submission'],
  ])('shows the position of the stored pair (%s)', async (_n, settings, checked) => {
    await renderAt(settings)
    expect(screen.getByRole('group', { name: GROUP })).toBeTruthy()
    for (const name of ['Off', 'Copy recipients only', 'Guest submission']) {
      expect(radio(name).checked).toBe(name === checked)
    }
  })

  it('shows what each choice allows, in words, tied to its radio', async () => {
    await renderAt({})
    expect(radio('Guest submission').getAttribute('aria-describedby')).toBeTruthy()
    const desc = document.getElementById(radio('Guest submission').getAttribute('aria-describedby')!)
    expect(desc?.textContent).toBe(
      'Anyone can file a ticket with the public form and follow it by email link. Includes copy recipients.',
    )
  })

  it('Copy recipients only writes guest submission false and guest copies true', async () => {
    const { patch } = await renderAt({})
    const user = userEvent.setup()
    await user.click(radio('Copy recipients only'))
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { guest_submission_enabled: false, guest_cc_enabled: true })
  })

  it('Off writes both keys false', async () => {
    const { patch } = await renderAt({ guest_submission_enabled: true })
    const user = userEvent.setup()
    await user.click(radio('Off'))
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { guest_submission_enabled: false, guest_cc_enabled: false })
  })

  it('Guest submission writes only its own key and leaves guest copies alone', async () => {
    const { patch } = await renderAt({ guest_cc_enabled: true })
    const user = userEvent.setup()
    await user.click(radio('Guest submission'))
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { guest_submission_enabled: true })
  })

  // S8: the guest's own link uploads only in Guest submission, so the switch is
  // unavailable in the other two positions, and says why.
  it('Guests may attach files is available in Guest submission', async () => {
    await renderAt({ guest_submission_enabled: true })
    const uploads = screen.getByRole('switch', { name: /guests may attach files/i }) as HTMLButtonElement
    expect(uploads.disabled).toBe(false)
    expect(screen.queryByText(/unavailable outside the guest submission position/i)).toBeNull()
  })

  it.each([
    ['Copy recipients only', { guest_cc_enabled: true, guest_attachments_enabled: true }],
    ['Off', { guest_attachments_enabled: true }],
  ])('Guests may attach files is unavailable in %s, and says so', async (_pos, settings) => {
    await renderAt(settings)
    const uploads = screen.getByRole('switch', { name: /guests may attach files/i }) as HTMLButtonElement
    expect(uploads.disabled).toBe(true)
    expect(screen.getByText(/unavailable outside the guest submission position/i)).toBeTruthy()
  })

  it('the Off description says copies are paused, and names the positions where a requester can', async () => {
    await renderAt({})
    const desc = document.getElementById(radio('Off').getAttribute('aria-describedby')!)
    expect(desc?.textContent).toBe(
      'Only people with an account can file tickets. Copies are paused: staff can still add them, but a copy reaches no ticket and is emailed nothing. A requester can copy people in Copy recipients only or Guest submission.',
    )
  })

  it('the Copy recipients only description says attaching needs the copy uploads switch', async () => {
    await renderAt({})
    const desc = document.getElementById(radio('Copy recipients only').getAttribute('aria-describedby')!)
    expect(desc?.textContent).toBe(
      'People without an account can be copied on tickets and use the link they are emailed to read and reply. To attach files, a copied person needs Allow file uploads from copy recipients, under Tickets, which is off by default. The public guest form stays off.',
    )
  })

  // S8: the three limits are shared by the guest's own link and a copy's link, so
  // they are enabled while either upload switch is effective. The guest's switch
  // is effective only in Guest submission; the copy's only while copy recipients
  // are on. Every position x upload-switch combination is pinned here.
  const POSITIONS: Record<'off' | 'cc' | 'submission', Record<string, unknown>> = {
    off: {},
    cc: { guest_cc_enabled: true },
    submission: { guest_submission_enabled: true },
  }
  const combos = (['off', 'cc', 'submission'] as const).flatMap((pos) =>
    [true, false].flatMap((guest) =>
      [true, false].flatMap((ticketCC) =>
        [true, false].map((copy) => ({ pos, guest, ticketCC, copy })),
      ),
    ),
  )
  it.each(combos)(
    'position $pos, guest switch $guest, copy recipients $ticketCC, copy uploads $copy',
    async ({ pos, guest, ticketCC, copy }) => {
      await renderAt({
        ...POSITIONS[pos],
        guest_attachments_enabled: guest,
        ticket_cc_enabled: ticketCC,
        ticket_cc_attachments_enabled: copy,
      })
      const limitsOn = (pos === 'submission' && guest) || (ticketCC && copy)
      const uploads = screen.getByRole('switch', { name: /guests may attach files/i }) as HTMLButtonElement
      expect(uploads.disabled).toBe(pos !== 'submission')
      expect((screen.getByRole('slider') as HTMLInputElement).disabled).toBe(!limitsOn)
      expect((screen.getByLabelText('Most files a guest can attach to one ticket') as HTMLInputElement).disabled).toBe(!limitsOn)
      expect((screen.getByLabelText('Guest uploads per ticket per hour') as HTMLInputElement).disabled).toBe(!limitsOn)
    },
  )

  it('the limits say they also cover files a copy recipient uploads through its link', async () => {
    await renderAt({})
    expect(screen.getByText(/also apply to files a copy recipient uploads through its link/i)).toBeTruthy()
  })

  it('the group has no axe violations', async () => {
    await renderAt({})
    const result = await axe.run(screen.getByRole('group', { name: GROUP }))
    expect(result.violations).toEqual([])
  })
})
