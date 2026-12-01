import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { AdminAuditEntry } from '@/api/types'

// H6: the Audit Log knows the connection entities, says what each connection
// entry is about, and names the door of what an assistant did.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/audit' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, hash, children, ...rest }: any) => <a href={`${to}${hash ? `#${hash}` : ''}`} {...rest}>{children}</a>,
}))

import { AdminAuditPage } from './AdminAuditPage'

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

function entry(o: Partial<AdminAuditEntry>): AdminAuditEntry {
  return {
    id: 'e-1', entity_type: 'ticket', entity_id: 't-1', action: 'resolved',
    actor_id: 'u-1', actor_name: 'Sam Staff', created_at: '2026-01-01T12:00:00Z', ...o,
  }
}

function serve(entries: AdminAuditEntry[]) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/audit'
        ? { entries, total: entries.length, total_capped: false, details_searched: false, has_more: false }
        : [],
    })) as never)
}

const row = async (text: RegExp | string) => (await screen.findByText(text)).closest('tr')!

describe('AdminAuditPage and connections', () => {
  it('offers oauth_grant and oauth_connections as entity types, after the older ones', async () => {
    serve([])
    renderWithQuery(<AdminAuditPage />)
    const select = await screen.findByLabelText('Entity type')
    const options = within(select).getAllByRole('option').map((o) => o.textContent)
    expect(options).toEqual(expect.arrayContaining(['oauth_grant', 'oauth_connections']))
    expect(options.slice(-2)).toEqual(['oauth_grant', 'oauth_connections'])
    await userEvent.selectOptions(select, 'oauth_grant')
    expect(api.get).toHaveBeenLastCalledWith('/admin/audit', expect.objectContaining({ params: expect.objectContaining({ entity_type: 'oauth_grant' }) }))
  })

  it('says which app an approval was for, and what it may do', async () => {
    serve([entry({
      entity_type: 'oauth_grant', action: 'connection_approved', after: { client_name: 'Claude', redirect_host: 'claude.ai', redirect_kind: 'web', scopes: 'tickets:read' },
    })])
    renderWithQuery(<AdminAuditPage />)
    const r = await row('Connection approved')
    expect(r.textContent).toContain('Claude · claude.ai · Read only')
  })

  it('says why a connection ended, from the side the server kept', async () => {
    serve([entry({
      entity_type: 'oauth_grant', action: 'connection_revoked',
      before: { client_name: 'Claude', redirect_host: 'claude.ai', scopes: 'tickets:read', connection_reason: 'refresh_reused' },
    })])
    renderWithQuery(<AdminAuditPage />)
    expect((await row('Connection revoked')).textContent).toContain('ended because a refresh token was used twice')
  })

  it('says how many and why for a person, and how many for the lot', async () => {
    serve([
      entry({ id: 'e-1', entity_type: 'user', action: 'connections_revoked', after: { connections_revoked: 2, connection_reason: 'password_reset' } }),
      entry({ id: 'e-2', entity_type: 'oauth_connections', action: 'all_connections_revoked', after: { connections_revoked: 9 } }),
    ])
    renderWithQuery(<AdminAuditPage />)
    expect((await row('Connections revoked')).textContent).toContain('2 connections ended: the password was reset')
    expect((await row('All connections revoked')).textContent).toContain('9 connections ended')
  })

  it('shows an app’s name as text, never markup', async () => {
    serve([entry({
      entity_type: 'oauth_grant', action: 'connection_approved', after: { client_name: '<img src=x onerror=alert(1)>', redirect_host: 'x.example', scopes: 'tickets:read' },
    })])
    renderWithQuery(<AdminAuditPage />)
    const r = await row('Connection approved')
    expect(r.querySelector('img')).toBeNull()
    expect(r.textContent).toContain('<img src=x onerror=alert(1)>')
  })

  it('names the door of what an assistant did, with ONE wording: via assistant', async () => {
    serve([entry({ via: 'mcp', credential_kind: 'oauth_token', credential_id: '11111111-1111-4111-8111-111111111111' })])
    renderWithQuery(<AdminAuditPage />)
    const r = await row('Resolved')
    expect(within(r).getByText('via MCP')).toBeTruthy()
    expect(within(r).getByText('via assistant')).toBeTruthy()
    expect(r.textContent).not.toMatch(/connected app/i)
  })

  it('adds nothing to an entry about something else', async () => {
    serve([entry({ entity_type: 'user', action: 'updated', before: { role: 'user' }, after: { role: 'staff' } })])
    renderWithQuery(<AdminAuditPage />)
    const r = await row('Updated')
    expect(r.textContent).not.toMatch(/ended/)
  })
})
