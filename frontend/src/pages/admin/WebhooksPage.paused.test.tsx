import { describe, expect, it, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// #450: a webhook made by an API key that has since been revoked or has expired
// is paused. The page says so, with the reason, and a signed-in administrator
// can re-approve it.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/webhooks' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { WebhooksPage } from './WebhooksPage'

const LIVE = {
  id: 'wh-1', url: 'https://example.com/live', events: ['*'], enabled: true,
  created_at: '2026-01-01T00:00:00Z', payload_format: 'raw', paused: false,
}
const PAUSED = {
  id: 'wh-2', url: 'https://example.com/orphan', events: ['*'], enabled: true,
  created_at: '2026-01-02T00:00:00Z', payload_format: 'raw', paused: true,
  paused_reason: "Its API key, or that key's owner, is no longer active",
}

beforeEach(() => {
  vi.restoreAllMocks()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

async function renderPage(paused: object = PAUSED) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/webhooks') return Promise.resolve({ data: [LIVE, paused] })
    return Promise.resolve({ data: [] })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const post = vi.spyOn(api, 'post').mockResolvedValue({ data: undefined } as any)
  renderWithQuery(<WebhooksPage />)
  await screen.findByRole('heading', { level: 1, name: 'Webhooks' })
  return post
}

const rowOf = async (url: string) => (await screen.findByText(url)).closest('tr') as HTMLElement

const UNREADABLE = {
  ...PAUSED, secret_unreadable: true, paused_reason: 'Its signing secret cannot be read; set a new one',
}

describe('a paused webhook', () => {
  // The badge's fallback (a server that sent no reason) and the History label
  // for a dropped retry both say what the server's reason says, so the two
  // places a person reads it cannot drift apart (#523).
  it('says the same thing without a server reason as the History label does', async () => {
    const { paused_reason: _omit, ...noReason } = PAUSED
    void _omit
    await renderPage(noReason)
    const paused = await rowOf(PAUSED.url)
    expect(within(paused).getByText(/^its api key, or that key's owner, is no longer active$/i)).toBeTruthy()
  })

  it('shows a Paused badge with the reason, and only on the paused one', async () => {
    await renderPage()
    const paused = await rowOf(PAUSED.url)
    expect(within(paused).getByText('Paused')).toBeTruthy()
    expect(within(paused).getByText(/its api key, or that key's owner, is no longer active/i)).toBeTruthy()
    expect(within(await rowOf(LIVE.url)).queryByText('Paused')).toBeNull()
  })

  it('offers Re-approve only on the paused one, and posts to its route', async () => {
    const post = await renderPage()
    expect(within(await rowOf(LIVE.url)).queryByRole('button', { name: 'Re-approve' })).toBeNull()

    await userEvent.click(within(await rowOf(PAUSED.url)).getByRole('button', { name: 'Re-approve' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/admin/webhooks/wh-2/reapprove'))
  })
})

describe('a webhook whose secret cannot be read', () => {
  it('asks for a new secret, which opens Edit, in place of Re-approve', async () => {
    await renderPage(UNREADABLE)
    const row = await rowOf(PAUSED.url)
    expect(within(row).queryByRole('button', { name: 'Re-approve' })).toBeNull()
    await userEvent.click(within(row).getByRole('button', { name: 'Enter a new signing secret' }))
    expect(screen.getByRole('form', { name: 'Edit webhook' })).toBeTruthy()
  })

  it('says to use Edit when a switch is refused for it', async () => {
    await renderPage(UNREADABLE)
    vi.spyOn(api, 'patch').mockRejectedValue({
      isAxiosError: true,
      response: { data: { error: { code: 'webhook_secret_unreadable', message: 'server words' } } },
    })
    await userEvent.click(within(await rowOf(PAUSED.url)).getByRole('button', { name: 'Disable' }))
    expect(await screen.findByText(/Choose Edit and enter a new one first/)).toBeTruthy()
  })
})

describe('the Webhooks page', () => {
  it('names the current signature headers', async () => {
    await renderPage()
    expect(screen.getByText('X-GHD-Signature-V2')).toBeTruthy()
    expect(screen.getByText('X-GHD-Timestamp')).toBeTruthy()
  })

  it('says the list could not be loaded, not that there are no webhooks', async () => {
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/admin/webhooks') return Promise.reject(new Error('down'))
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<WebhooksPage />)
    expect((await screen.findByRole('alert')).textContent).toContain('Could not load webhooks')
    expect(screen.queryByText(/No webhooks yet/)).toBeNull()
  })

  it('says the history could not be loaded, not that there were no deliveries', async () => {
    vi.spyOn(api, 'get').mockImplementation(((url: string) => {
      if (url === '/admin/webhooks') return Promise.resolve({ data: [LIVE] })
      if (url.endsWith('/deliveries')) return Promise.reject(new Error('down'))
      return Promise.resolve({ data: [] })
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    }) as any)
    renderWithQuery(<WebhooksPage />)
    await userEvent.click(within(await rowOf(LIVE.url)).getByRole('button', { name: 'History' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Could not load deliveries')
    expect(screen.queryByText('No deliveries yet.')).toBeNull()
  })
})
