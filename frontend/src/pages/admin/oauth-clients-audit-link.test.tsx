import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/oauth-clients' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, hash, children, ...rest }: any) => (
    <a
      href={`${to}${search ? `?${new URLSearchParams(search)}` : ''}${hash ? `#${hash}` : ''}`}
      {...rest}
    >
      {children}
    </a>
  ),
}))

import { OAuthClientsPage } from './OAuthClientsPage'

// 1.3.0: every audit entry names the OAuth client that wrote it, by its row id
// (not the public client_id), so a client can answer "what did this do?".

const base = { scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z', user_id: 'u-9', groups: [] }
const CLIENTS = [
  { ...base, id: 'row-1', client_id: 'public-1', name: 'Sync' },
  { ...base, id: 'row-2', client_id: 'public-2', name: 'Bridge' },
]

beforeEach(() => {
  useAuthStore.setState({
    user: { id: 'u-0', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/oauth-clients' ? CLIENTS : [] })) as never)
})
afterEach(() => {
  window.location.hash = ''
  // @ts-expect-error jsdom has none; the test installs one
  delete Element.prototype.scrollIntoView
  vi.restoreAllMocks()
})

describe('the OAuth clients list', () => {
  it('links each client to the audit log filtered by its row id', async () => {
    renderWithQuery(<OAuthClientsPage />)
    for (const [clientID, rowID] of [['public-1', 'row-1'], ['public-2', 'row-2']]) {
      const row = (await screen.findByText(clientID)).closest('tr')!
      const link = within(row).getByRole('link', { name: /what this client did/i })
      expect(link.getAttribute('href')).toBe(`/admin/audit?credential_id=${rowID}`)
    }
  })

  it('gives each row the anchor an audit chip links to', async () => {
    renderWithQuery(<OAuthClientsPage />)
    const row = (await screen.findByText('public-1')).closest('tr')!
    expect(row.id).toBe('client-row-1')
  })

  // A chip on the audit page links here with the row in the address. The rows
  // arrive after a fetch, so the browser has already looked for the fragment and
  // found nothing; the page scrolls to the row and marks it itself.
  it('scrolls to the row the address names, once the rows are loaded, and marks it', async () => {
    const scrolled: string[] = []
    Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this.id) })
    window.location.hash = '#client-row-2'
    renderWithQuery(<OAuthClientsPage />)

    const row = (await screen.findByText('public-2')).closest('tr')!
    await waitFor(() => expect(row.getAttribute('data-linked')).toBe('true'))
    // (other things on the page scroll too; the rows are the ones with an id)
    expect(scrolled.filter((id) => id.startsWith('client-'))).toEqual(['client-row-2'])
    expect((await screen.findByText('public-1')).closest('tr')!.getAttribute('data-linked')).toBeNull()
  })

  it('marks no row when the address names none', async () => {
    const scrolled: string[] = []
    Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this.id) })
    renderWithQuery(<OAuthClientsPage />)
    await screen.findByText('public-2')
    expect(document.querySelector('[data-linked]')).toBeNull()
    expect(scrolled.filter((id) => id.startsWith('client-'))).toEqual([])
  })
})
