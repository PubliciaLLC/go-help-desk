import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import axe from 'axe-core'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Admin -> Tickets (design 3.2): the copy-recipients switch and its three
// limits, all written by a session and shown. Defaults are 10, 10 and 3.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { GeneralSettingsPage } from '../../settings/GeneralSettingsPage'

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
  const page = renderWithQuery(<GeneralSettingsPage />)
  await screen.findByRole('heading', { name: 'General' })
  await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
  return { patch, container: page.container }
}

const save = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!

describe('TicketsSection.cc', () => {
  it('shows the limits at their defaults when nothing is stored', async () => {
    await renderAt({})
    expect((screen.getByRole('switch', { name: 'Allow copy recipients on tickets' }) as HTMLButtonElement).getAttribute('aria-checked')).toBe('false')
    expect((screen.getByRole('spinbutton', { name: 'Most copy recipients on one ticket' }) as HTMLInputElement).value).toBe('10')
    expect((screen.getByRole('spinbutton', { name: 'Copies added per hour' }) as HTMLInputElement).value).toBe('10')
    expect((screen.getByRole('spinbutton', { name: 'New copy recipients per address per day' }) as HTMLInputElement).value).toBe('3')
  })

  it('saves the switch and a changed limit under their setting names', async () => {
    const { patch } = await renderAt({})
    const user = userEvent.setup()
    await user.click(screen.getByRole('switch', { name: 'Allow copy recipients on tickets' }))
    const perTicket = screen.getByRole('spinbutton', { name: 'Most copy recipients on one ticket' })
    await user.clear(perTicket)
    await user.type(perTicket, '4')
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { ticket_cc_enabled: true, ticket_cc_max_per_ticket: 4 })
  })

  // S13: the guest side's daily copy budget is an administrator's setting, and
  // it has a field beside the other three limits.
  it('shows the guest side\'s daily limit at its default, 100', async () => {
    await renderAt({})
    expect((screen.getByRole('spinbutton', { name: 'Copies guests may add per day' }) as HTMLInputElement).value).toBe('100')
  })

  it('saves a changed guest side daily limit under its setting name', async () => {
    const { patch } = await renderAt({})
    const user = userEvent.setup()
    const perDay = screen.getByRole('spinbutton', { name: 'Copies guests may add per day' })
    await user.clear(perDay)
    await user.type(perDay, '150')
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { ticket_cc_guest_adds_per_day: 150 })
  })

  // S8: the copy recipients' upload switch is a control of the copy section, shown
  // only while copy recipients are on.
  it('hides the copy uploads switch while copy recipients are off', async () => {
    await renderAt({ ticket_cc_enabled: false })
    expect(screen.queryByRole('switch', { name: 'Allow file uploads from copy recipients' })).toBeNull()
  })

  it('shows the copy uploads switch, off by default, when copy recipients are on, and saves it', async () => {
    const { patch } = await renderAt({ ticket_cc_enabled: true })
    const user = userEvent.setup()
    const uploads = screen.getByRole('switch', { name: 'Allow file uploads from copy recipients' }) as HTMLButtonElement
    expect(uploads.getAttribute('aria-checked')).toBe('false')
    await user.click(uploads)
    await user.click(save())
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch).toHaveBeenCalledWith('/admin/settings', { ticket_cc_attachments_enabled: true })
  })

  // In the guest position Off every copy is paused (a copy reaches no ticket and
  // is emailed nothing). The switch's description says so, and says where
  // requesters get the field.
  it('says that in the Off position copies are paused, and where requesters get the field', async () => {
    await renderAt({})
    const desc = screen.getByText(/Where the guest position is Off, copies are paused/)
    expect(desc.textContent).toContain('Requesters get the copy field in the other two positions')
  })

  it('has no axe violations in the copy recipients section', async () => {
    await renderAt({})
    // The region rule asks for a landmark around the page, which a section
    // rendered on its own does not have.
    const result = await axe.run(screen.getByRole('switch', { name: 'Allow copy recipients on tickets' }).closest('section') ?? document.body, {
      rules: { region: { enabled: false } },
    })
    expect(result.violations).toEqual([])
  })
})
