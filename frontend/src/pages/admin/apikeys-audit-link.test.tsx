import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/api-keys' } }),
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

import { APIKeysPage } from './APIKeysPage'

// 1.3.0: every audit entry names the key that wrote it, so a key can answer
// "what did this do?": a link to the audit page filtered by the key's id.

const KEYS = [
  { id: 'k-1', name: 'Hermes', user_id: 'u-1', owner_name: 'Ada', owner_email: 'a@example.com', scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z' },
  { id: 'k-2', name: 'Bridge', user_id: 'u-1', owner_name: 'Ada', owner_email: 'a@example.com', scopes: ['tickets:read'], created_at: '2026-01-01T00:00:00Z' },
]

beforeEach(() => {
  useAuthStore.setState({
    user: { id: 'u-0', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/api-keys' ? KEYS : [] })) as never)
})
afterEach(() => {
  window.location.hash = ''
  // @ts-expect-error jsdom has none; the test installs one
  delete Element.prototype.scrollIntoView
  vi.restoreAllMocks()
})

describe('the API keys list', () => {
  it('links each key to the audit log filtered by that key', async () => {
    renderWithQuery(<APIKeysPage />)
    for (const [name, id] of [['Hermes', 'k-1'], ['Bridge', 'k-2']]) {
      const row = (await screen.findByText(name)).closest('tr')!
      const link = within(row).getByRole('link', { name: /what this key did/i })
      expect(link.getAttribute('href')).toBe(`/admin/audit?credential_id=${id}`)
    }
  })

  it('gives each row the anchor an audit chip links to', async () => {
    renderWithQuery(<APIKeysPage />)
    const row = (await screen.findByText('Hermes')).closest('tr')!
    expect(row.id).toBe('key-k-1')
  })

  // A chip on the audit page links here with the row in the address. The rows
  // arrive after a fetch, so the browser has already looked for the fragment and
  // found nothing; the page scrolls to the row and marks it itself.
  it('scrolls to the row the address names, once the rows are loaded, and marks it', async () => {
    const scrolled: string[] = []
    Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this.id) })
    window.location.hash = '#key-k-2'
    renderWithQuery(<APIKeysPage />)

    const row = (await screen.findByText('Bridge')).closest('tr')!
    await waitFor(() => expect(row.getAttribute('data-linked')).toBe('true'))
    // (other things on the page scroll too; the rows are the ones with an id)
    expect(scrolled.filter((id) => id.startsWith('key-'))).toEqual(['key-k-2'])
    expect((await screen.findByText('Hermes')).closest('tr')!.getAttribute('data-linked')).toBeNull()
  })

  it('marks no row when the address names none', async () => {
    const scrolled: string[] = []
    Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this.id) })
    renderWithQuery(<APIKeysPage />)
    await screen.findByText('Bridge')
    expect(document.querySelector('[data-linked]')).toBeNull()
    expect(scrolled.filter((id) => id.startsWith('key-'))).toEqual([])
  })
})
