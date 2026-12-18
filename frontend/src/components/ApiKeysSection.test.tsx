import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { ApiKeysSection } from './ApiKeysSection'

// The page-level behaviour is in pages/account-api-keys.test.tsx; this is the
// component on its own, and the refusals a server can answer with.

function signedInAs(role: 'staff' | 'admin' | 'user', canCreate: boolean) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 's@example.com', display_name: 'S', role, mfa_enabled: false,
      created_at: '', updated_at: '', can_create_api_keys: canCreate,
    },
  })
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/me/api-keys/scopes' ? [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }] : [],
    })) as never)
})
afterEach(() => vi.restoreAllMocks())

describe('ApiKeysSection', () => {
  it('shows the server’s reason when a key is refused, and keeps the form filled in', async () => {
    signedInAs('staff', true)
    const refusal = new AxiosError('x', '400', undefined, undefined, {
      status: 400, statusText: '', headers: {}, config: {} as never,
      data: { error: { code: 'invalid_scope', message: 'scope "users:read" is not available to a key owned by a staff account' } },
    })
    vi.spyOn(api, 'post').mockRejectedValue(refusal)
    renderWithQuery(<ApiKeysSection />)

    // Two when the list is empty: the header's and the empty state's.
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add new key' }))[0])
    await userEvent.type(await screen.findByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))

    expect((await screen.findByRole('alert')).textContent).toMatch(/not available to a key owned by a staff account/)
    expect((screen.getByPlaceholderText(/key name/i) as HTMLInputElement).value).toBe('ci')
  })

  it('needs a name and at least one permission before it will create', async () => {
    signedInAs('staff', true)
    renderWithQuery(<ApiKeysSection />)
    // Two when the list is empty: the header's and the empty state's.
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add new key' }))[0])
    const create = await screen.findByRole('button', { name: 'Create key' })
    expect((create as HTMLButtonElement).disabled).toBe(true)
    await userEvent.type(screen.getByPlaceholderText(/key name/i), 'ci')
    expect((create as HTMLButtonElement).disabled).toBe(true)
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    expect((create as HTMLButtonElement).disabled).toBe(false)
  })

  it('renders nothing for a requester', () => {
    signedInAs('user', false)
    const { container } = renderWithQuery(<ApiKeysSection />)
    expect(container.textContent).toBe('')
  })
})

// #871: the form is behind the section's Add button, so the keys a person
// already has are what they see first.
describe('ApiKeysSection create form is collapsed (#871)', () => {
  const MINE = {
    id: 'k-1', name: 'laptop', user_id: 'u-1', scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z',
  }

  function serveKeys(keys: unknown[]) {
    vi.spyOn(api, 'get').mockImplementation(((url: string) =>
      Promise.resolve({
        data: url === '/me/api-keys/scopes' ? [{ scope: 'tickets:read', resource: 'tickets', action: 'read' }]
          : url === '/me/api-keys' ? keys : [],
      })) as never)
  }

  it('is collapsed by default, with the keys listed and the Add button', async () => {
    signedInAs('staff', true)
    serveKeys([MINE])
    renderWithQuery(<ApiKeysSection />)
    expect(await screen.findByText('laptop')).toBeTruthy()
    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Create key' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Add new key' }).getAttribute('aria-expanded')).toBe('false')
  })

  it('opens in place with focus on the name; a dirty Escape asks, and Discard closes and clears', async () => {
    signedInAs('staff', true)
    serveKeys([MINE])
    renderWithQuery(<ApiKeysSection />)
    // Two when the list is empty: the header's and the empty state's.
    const header = (await screen.findAllByRole('button', { name: 'Add new key' }))[0]
    await userEvent.click(header)
    const name = await screen.findByPlaceholderText(/key name/i)
    await waitFor(() => expect(document.activeElement).toBe(name))
    await userEvent.type(name, 'ci')
    await userEvent.keyboard('{Escape}')
    await userEvent.click(await screen.findByRole('button', { name: 'Discard' }))

    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    await waitFor(() => expect(document.activeElement).toBe(header))
    await userEvent.click(header)
    expect((await screen.findByPlaceholderText(/key name/i) as HTMLInputElement).value).toBe('')
  })

  it('Cancel on a pristine form closes it at once, with focus back on the header button', async () => {
    signedInAs('staff', true)
    serveKeys([MINE])
    renderWithQuery(<ApiKeysSection />)
    const header = (await screen.findAllByRole('button', { name: 'Add new key' }))[0]
    await userEvent.click(header)
    await screen.findByPlaceholderText(/key name/i)
    await userEvent.click(within(document.getElementById(header.getAttribute('aria-controls')!)!).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
    await waitFor(() => expect(document.activeElement).toBe(header))
  })

  it('Cancel on a dirty form asks first, and Keep editing keeps what was typed', async () => {
    signedInAs('staff', true)
    serveKeys([MINE])
    renderWithQuery(<ApiKeysSection />)
    const header = (await screen.findAllByRole('button', { name: 'Add new key' }))[0]
    await userEvent.click(header)
    await userEvent.type(await screen.findByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(within(document.getElementById(header.getAttribute('aria-controls')!)!).getByRole('button', { name: 'Cancel' }))
    const dialog = await screen.findByRole('dialog', { name: 'Discard what you typed?' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Keep editing' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect((screen.getByPlaceholderText(/key name/i) as HTMLInputElement).value).toBe('ci')
  })

  it('creating closes the form, announces it, and keeps the token shown', async () => {
    signedInAs('staff', true)
    serveKeys([MINE])
    vi.spyOn(api, 'post').mockResolvedValue({ data: { id: 'k-2', name: 'ci', token: 'GHD_token' } } as never)
    renderWithQuery(<ApiKeysSection />)
    // Two when the list is empty: the header's and the empty state's.
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add new key' }))[0])
    await userEvent.type(await screen.findByPlaceholderText(/key name/i), 'ci')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'tickets:read' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create key' }))

    expect((await screen.findByText('Key created')).closest('[aria-live="polite"]')).toBeTruthy()
    expect(screen.queryByPlaceholderText(/key name/i)).toBeNull()
    expect(screen.getByText('GHD_token')).toBeTruthy()
    // The token is the result of the create, so focus goes to it.
    await waitFor(() => expect(document.activeElement?.textContent).toContain('GHD_token'))
  })

  it('an empty list says what the section is for and offers the Add button', async () => {
    signedInAs('staff', true)
    serveKeys([])
    renderWithQuery(<ApiKeysSection />)
    const text = await screen.findByText(/No API keys yet/)
    expect(within(text.closest('td') ?? text.parentElement!).getByRole('button', { name: 'Add new key' })).toBeTruthy()
  })

  it('a person who cannot create keys has no Add button', async () => {
    signedInAs('staff', false)
    serveKeys([MINE])
    renderWithQuery(<ApiKeysSection />)
    expect(await screen.findByText('laptop')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Add new key' })).toBeNull()
  })
})
