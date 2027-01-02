import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'

vi.mock('@tanstack/react-router', () => ({
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, hash, children, ...rest }: any) => (
    <a href={`${to}${hash ? `#${hash}` : ''}`} {...rest}>{children}</a>
  ),
}))

import { AuditProvenance } from './AuditProvenance'
import { DOOR_LABELS } from '@/lib/auditDoors'

// Which door an entry came through and what kind of credential opened it
// (migration 000075): "via MCP", "via API key", "via OAuth client", "via
// assistant". A person's session is the ordinary case and says nothing.

const chips = (c: HTMLElement) => Array.from(c.querySelectorAll('[data-provenance]')).map((n) => n.textContent)

describe('AuditProvenance', () => {
  it('says nothing for a session, and for an entry with no provenance', () => {
    for (const props of [{ via: 'web' as const }, {}, { via: undefined, credentialKind: undefined }]) {
      const { container, unmount } = render(<AuditProvenance {...props} />)
      expect(chips(container)).toEqual([])
      unmount()
    }
  })

  it.each([
    [{ via: 'mcp', credentialKind: 'api_key' }, ['via MCP', 'via API key']],
    [{ via: 'api', credentialKind: 'api_key' }, ['via API key']],
    [{ via: 'api', credentialKind: 'oauth_client' }, ['via OAuth client']],
    [{ via: 'mcp', credentialKind: 'oauth_token' }, ['via MCP', 'via assistant']],
    [{ via: 'mcp' }, ['via MCP']],
    [{ via: 'guest' }, ['via guest']],
    [{ via: 'system' }, ['via system']],
    [{ via: 'cli' }, ['via CLI']],
  ] as const)('%j reads %j', (props, want) => {
    const { container } = render(<AuditProvenance {...props} />)
    expect(chips(container)).toEqual(want)
  })

  it('links a key to its row on the API Keys page, and a client to its row on the OAuth Clients page', () => {
    render(<AuditProvenance via="api" credentialKind="api_key" credentialId="k-1" />)
    expect(screen.getByRole('link', { name: 'Show this API key' }).getAttribute('href')).toBe('/admin/api-keys#key-k-1')

    render(<AuditProvenance via="api" credentialKind="oauth_client" credentialId="c-1" />)
    expect(screen.getByRole('link', { name: 'Show this OAuth client' }).getAttribute('href')).toBe('/admin/oauth-clients#client-c-1')
  })

  // A page of chips that all read "via API key" go to different rows: what the
  // link does is its name, and what it says is still the chip.
  it('names what a credential link does, and still reads as the chip', () => {
    const { container } = render(
      <>
        <AuditProvenance via="api" credentialKind="api_key" credentialId="k-1" />
        <AuditProvenance via="api" credentialKind="oauth_client" credentialId="c-1" />
      </>,
    )
    expect(chips(container)).toEqual(['via API key', 'via OAuth client'])
    expect(screen.getAllByRole('link').map((a) => a.getAttribute('aria-label'))).toEqual(['Show this API key', 'Show this OAuth client'])
  })

  // The Door filter and the chips are one vocabulary.
  it('words every door as the Door filter does', () => {
    for (const via of ['mcp', 'guest', 'system', 'cli'] as const) {
      const { container, unmount } = render(<AuditProvenance via={via} />)
      expect(chips(container)).toEqual([DOOR_LABELS[via]])
      unmount()
    }
  })

  it('does not link without an id (the ticket feed never has one), and does not link a connection token', () => {
    render(<AuditProvenance via="api" credentialKind="api_key" />)
    render(<AuditProvenance via="api" credentialKind="oauth_client" />)
    expect(screen.queryByRole('link')).toBeNull()

    render(<AuditProvenance via="mcp" credentialKind="oauth_token" credentialId="t-1" />)
    expect(screen.queryByRole('link')).toBeNull()
  })
})
