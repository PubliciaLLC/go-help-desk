import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// 1.3.0 credential limits, as the forms say them. A webhook secret is at least
// 16 characters when one is given (400 secret_too_short); a key's or client's
// name is 1 to 100 characters (400 invalid_name). The server enforces both; the
// forms say so before the person types and show its refusal where they are
// typing.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

import { WebhooksPage } from './WebhooksPage'
import { OAuthClientsPage } from './OAuthClientsPage'
import { APIKeysPage } from './APIKeysPage'

function refusal(code: string, message: string) {
  const err = new AxiosError('Request failed', '400')
  err.response = { status: 400, data: { error: { code, message } }, statusText: '', headers: {}, config: {} as never }
  return err
}

beforeEach(() => {
  useAuthStore.setState({
    user: { id: 'u-0', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/security-warnings' ? { insecure_secrets: [] } : [] })) as never)
})
afterEach(() => vi.restoreAllMocks())

// The create forms sit behind the header's Add button (#871).
async function openForm(name: string) {
  await userEvent.click((await screen.findAllByRole('button', { name }))[0])
}

describe('the webhook secret field', () => {
  it('says at least 16 characters, and that empty means unsigned, on a new webhook', async () => {
    renderWithQuery(<WebhooksPage />)
    await openForm('Add new webhook')
    const form = await screen.findByRole('form', { name: 'New webhook' })
    expect(within(form).getByText(/At least 16 characters/)).toBeTruthy()
    expect(within(form).getByText(/leave it empty to send deliveries unsigned/i)).toBeTruthy()
  })

  it('says at least 16 characters, and that empty keeps the secret, when editing', async () => {
    vi.spyOn(api, 'get').mockImplementation(((url: string) =>
      Promise.resolve({
        data: url === '/admin/webhooks'
          ? [{ id: 'wh-1', url: 'https://hooks.example.com/x', url_masked: 'https://hooks.example.com/…', events: ['ticket.created'], enabled: true, created_at: '2026-01-01T00:00:00Z', payload_format: 'raw' }]
          : url === '/admin/security-warnings' ? { insecure_secrets: [] } : [],
      })) as never)
    renderWithQuery(<WebhooksPage />)
    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    const form = await screen.findByRole('form', { name: 'Edit webhook' })
    expect(within(form).getByText(/At least 16 characters/)).toBeTruthy()
    expect(within(form).getByText(/Leave empty to keep the current secret/)).toBeTruthy()
  })

  it('shows secret_too_short where the person typed it', async () => {
    const message = 'the secret must be at least 16 characters'
    vi.spyOn(api, 'post').mockRejectedValue(refusal('secret_too_short', message))
    renderWithQuery(<WebhooksPage />)
    await openForm('Add new webhook')
    const form = await screen.findByRole('form', { name: 'New webhook' })
    await userEvent.type(within(form).getByLabelText('Webhook URL'), 'https://hooks.example.com/x')
    await userEvent.type(within(form).getByLabelText('Secret'), 'short')
    await userEvent.click(within(form).getByRole('checkbox', { name: 'All events' }))
    await userEvent.click(within(form).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(within(form).getByRole('alert').textContent).toBe(message))
  })
})

describe('names', () => {
  it('stops a key name at 100 characters', async () => {
    renderWithQuery(<APIKeysPage />)
    await openForm('Add new key')
    expect((await screen.findByPlaceholderText(/key name/i)).getAttribute('maxlength')).toBe('100')
  })

  it('stops an OAuth client name at 100 characters', async () => {
    renderWithQuery(<OAuthClientsPage />)
    await openForm('Add new OAuth client')
    expect((await screen.findByPlaceholderText(/client name/i)).getAttribute('maxlength')).toBe('100')
  })

  it('shows invalid_name on the OAuth client form', async () => {
    const message = 'the name must be 1 to 100 characters, with no control characters'
    vi.spyOn(api, 'post').mockRejectedValue(refusal('invalid_name', message))
    vi.spyOn(api, 'get').mockImplementation(((url: string) =>
      Promise.resolve({
        data: url === '/admin/scopes' ? [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }] : [],
      })) as never)
    renderWithQuery(<OAuthClientsPage />)
    await openForm('Add new OAuth client')
    await userEvent.type(await screen.findByPlaceholderText(/client name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(screen.getAllByRole('alert').map((a) => a.textContent)).toContain(message))
  })
})
