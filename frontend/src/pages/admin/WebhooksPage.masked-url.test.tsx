import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// 1.3.0 (DE-7): a webhook's address is the credential for Slack, Teams and
// Discord. Every response carries `url_masked`; `url` goes to a signed-in
// session only. The page is only ever used by a session, so it always gets
// `url`, but it must not break, or show an empty cell, if it does not.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/webhooks' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { WebhooksPage } from './WebhooksPage'

const MASKED = 'https://hooks.slack.com/…'
const HOOK = {
  id: 'wh-1', url_masked: MASKED, events: ['ticket.created'], enabled: true,
  created_at: '2026-01-01T00:00:00Z', payload_format: 'slack',
}

beforeEach(() => {
  useAuthStore.setState({
    user: { id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/webhooks' ? [HOOK] : [] })) as never)
})
afterEach(() => vi.restoreAllMocks())

describe('a webhook the server sent without its address', () => {
  it('shows the masked address in the list', async () => {
    renderWithQuery(<WebhooksPage />)
    expect(await screen.findByText(MASKED)).toBeTruthy()
  })

  it('shows it read-only when editing, and sends no url on save', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
    renderWithQuery(<WebhooksPage />)
    await screen.findByText(MASKED)
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))

    const form = await screen.findByRole('form', { name: 'Edit webhook' })
    expect(within(form).queryByLabelText('Webhook URL')).toBeNull()
    expect(within(form).getByText(MASKED)).toBeTruthy()

    await userEvent.click(within(form).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls[0][1]).not.toHaveProperty('url')
  })

  it('names the masked address in the delete question', async () => {
    renderWithQuery(<WebhooksPage />)
    await screen.findByText(MASKED)
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(MASKED)).toBeTruthy()
  })
})
