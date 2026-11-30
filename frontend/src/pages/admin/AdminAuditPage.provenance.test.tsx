import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { AdminAuditEntry } from '@/api/types'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/audit' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, hash, children, ...rest }: any) => (
    <a href={`${to}${hash ? `#${hash}` : ''}`} {...rest}>{children}</a>
  ),
}))

import { AdminAuditPage } from './AdminAuditPage'

// Migration 000075: the admin audit page says which door each entry came through
// and which key or client opened it, filters by both, and says what a changed
// custom field was called.

const KEY_ID = '11111111-1111-4111-8111-111111111111'

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'admin-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => {
  window.history.replaceState({}, '', '/')
  vi.restoreAllMocks()
})

function entry(o: Partial<AdminAuditEntry> = {}): AdminAuditEntry {
  return {
    id: 'e-1', entity_type: 'ticket', entity_id: 't-1', action: 'resolved',
    actor_id: 'u-1', actor_name: 'Sam Staff', created_at: '2026-01-01T12:00:00Z', ...o,
  }
}

function mockList(entries: AdminAuditEntry[]) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/audit'
        ? { entries, total: entries.length, total_capped: false, details_searched: false, has_more: false }
        : [],
    })) as never)
}

const auditParams = (get: ReturnType<typeof mockList>) => {
  const calls = get.mock.calls.filter((c) => c[0] === '/admin/audit')
  return (calls[calls.length - 1]?.[1] as { params: Record<string, unknown> } | undefined)?.params ?? {}
}

describe('AdminAuditPage provenance', () => {
  it('sends no via or credential_id until one is chosen', async () => {
    const get = mockList([entry()])
    renderWithQuery(<AdminAuditPage />)
    await screen.findByText('Resolved')
    expect(auditParams(get).via).toBeUndefined()
    expect(auditParams(get).credential_id).toBeUndefined()
  })

  it('offers the six doors and sends the one chosen', async () => {
    const get = mockList([entry()])
    renderWithQuery(<AdminAuditPage />)
    const door = (await screen.findByLabelText('Door')) as HTMLSelectElement
    expect(Array.from(door.options).map((o) => o.value)).toEqual(['', 'web', 'api', 'mcp', 'guest', 'system', 'cli'])
    // in the words of the chips
    expect(Array.from(door.options).map((o) => o.text)).toEqual(['Any', 'via web', 'via API', 'via MCP', 'via guest', 'via system', 'via CLI'])

    fireEvent.change(door, { target: { value: 'mcp' } })
    await waitFor(() => expect(auditParams(get).via).toBe('mcp'))

    fireEvent.change(door, { target: { value: '' } })
    await waitFor(() => expect(auditParams(get).via).toBeUndefined())
  })

  it('shows the door and credential chips on a row, the credential linked to its page', async () => {
    mockList([
      entry({ via: 'api', credential_kind: 'api_key', credential_id: KEY_ID }),
      entry({ id: 'e-2', via: 'web', actor_name: 'Pat Person' }),
    ])
    renderWithQuery(<AdminAuditPage />)
    const row = (await screen.findByText('Sam Staff')).closest('tr')!
    const link = within(row).getByRole('link', { name: 'Show this API key' })
    expect(link.getAttribute('href')).toBe(`/admin/api-keys#key-${KEY_ID}`)

    const session = screen.getByText('Pat Person').closest('tr')!
    expect(within(session).queryByText(/^via /)).toBeNull()
  })

  it('starts filtered by the credential a link names, and clears it', async () => {
    window.history.replaceState({}, '', `/admin/audit?credential_id=${KEY_ID}`)
    const get = mockList([entry({ via: 'api', credential_kind: 'api_key', credential_id: KEY_ID })])
    renderWithQuery(<AdminAuditPage />)

    await screen.findByText('Sam Staff')
    expect(auditParams(get).credential_id).toBe(KEY_ID)
    expect(screen.getByText(KEY_ID)).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Clear credential' }))
    await waitFor(() => expect(auditParams(get).credential_id).toBeUndefined())
    expect(screen.queryByText(KEY_ID)).toBeNull()
  })

  // A reload, or Back, would otherwise read the address again and apply the
  // filter the person just took off.
  it('takes the credential out of the address when it is cleared, and leaves the rest', async () => {
    window.history.replaceState({ keep: 1 }, '', `/admin/audit?credential_id=${KEY_ID}&other=1#top`)
    mockList([entry()])
    renderWithQuery(<AdminAuditPage />)
    await screen.findByText('Sam Staff')

    fireEvent.click(screen.getByRole('button', { name: 'Clear credential' }))
    await waitFor(() => expect(window.location.search).toBe('?other=1'))
    expect(window.location.pathname).toBe('/admin/audit')
    expect(window.location.hash).toBe('#top')
    expect(window.history.state).toEqual({ keep: 1 })
  })

  it('names the credential filter for what it is, not as a label of nothing', async () => {
    window.history.replaceState({}, '', `/admin/audit?credential_id=${KEY_ID}`)
    mockList([entry()])
    renderWithQuery(<AdminAuditPage />)
    await screen.findByText('Sam Staff')
    expect(screen.queryByText('Credential', { selector: 'label' })).toBeNull()
    const group = screen.getByRole('group', { name: 'Credential' })
    expect(within(group).getByText(KEY_ID)).toBeTruthy()
    expect(within(group).getByRole('button', { name: 'Clear credential' })).toBeTruthy()
  })

  it('ignores a credential_id in the address that is not a UUID', async () => {
    window.history.replaceState({}, '', '/admin/audit?credential_id=nonsense')
    const get = mockList([entry()])
    renderWithQuery(<AdminAuditPage />)
    await screen.findByText('Sam Staff')
    expect(auditParams(get).credential_id).toBeUndefined()
  })

  // A replaced value writes an entry whose two sides are the same
  // ({field_def_id, field_name, value_set: true}), so the diff shows nothing.
  it('names the field a custom_field_changed entry changed', async () => {
    const side = { field_def_id: 'f-1', field_name: 'Asset tag', value_set: true }
    mockList([entry({ action: 'custom_field_changed', before: side, after: side })])
    renderWithQuery(<AdminAuditPage />)
    const row = (await screen.findByText('Custom field changed')).closest('tr')!
    expect(within(row).getByText('Asset tag')).toBeTruthy()
  })

  it('says a custom field changed when the entry has no name', async () => {
    mockList([entry({ action: 'custom_field_changed', before: null, after: null })])
    renderWithQuery(<AdminAuditPage />)
    const row = (await screen.findByText('Custom field changed')).closest('tr')!
    expect(within(row).queryByText('Asset tag')).toBeNull()
  })
})
