import { describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// Secrets at rest (1.3.0): a stored secret that the start could not open reads
// as unset, and its webhook is paused, so the banner must say so. A secret that
// was found in clear and sealed at start is a configuration notice.

function mockWarnings(secretsAtRest?: {
  key_id: string
  plaintext: number
  unreadable: string[]
  unreadable_totp_accounts: number
}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/security-warnings') {
      return Promise.resolve({
        data: {
          insecure_secrets: [],
          attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' },
          secrets_at_rest: secretsAtRest,
        },
      })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the secrets at rest warning', () => {
  it('says which stored secrets cannot be read and what that does', async () => {
    mockWarnings({
      key_id: '0123456789abcdef',
      plaintext: 0,
      unreadable: ['settings/oidc_client_secret', 'webhook_configs.secret/6f1c0a52-0000-4000-8000-000000000001'],
      unreadable_totp_accounts: 0,
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('Stored secrets cannot be read')
    expect(text).toContain('2 stored secrets')
    expect(text).toContain('settings/oidc_client_secret')
    expect(text).toContain('webhook_configs.secret/6f1c0a52-0000-4000-8000-000000000001')
    expect(text).toContain('paused')
    expect(text).toContain('SESSION_SECRET')
  })

  it('does not blame a different SESSION_SECRET or offer adopt-secrets-key to a running server', async () => {
    mockWarnings({
      key_id: '0123456789abcdef',
      plaintext: 0,
      unreadable: ['settings/oidc_client_secret'],
      unreadable_totp_accounts: 0,
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    // The running server reads these under its own key, so the cause is not a
    // SESSION_SECRET mismatch that the operator can fix by putting it back.
    expect(text).not.toContain('sealed under a different SESSION_SECRET')
    expect(text).not.toContain('Put back')
    // adopt-secrets-key refuses while the key opens the check row, so it is
    // advice for a refused start only, never for this banner.
    expect(text).not.toContain('adopt-secrets-key')
  })

  it('says how to fix an unreadable setting: set it again', async () => {
    mockWarnings({
      key_id: '0123456789abcdef',
      plaintext: 0,
      unreadable: ['settings/oidc_client_secret'],
      unreadable_totp_accounts: 0,
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('not open with this instance')
    expect(text).toContain('set each listed value again')
    expect(text).toContain('until the server restarts')
  })

  it('says how many authenticator-app secrets cannot be read and what happens to those accounts', async () => {
    mockWarnings({
      key_id: '0123456789abcdef',
      plaintext: 0,
      unreadable: ['users.mfa_secret/6f1c0a52-0000-4000-8000-000000000002'],
      unreadable_totp_accounts: 1,
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('1 authenticator-app secret cannot be read')
    expect(text).toContain('reset')
  })

  it('says a secret was found in clear and has been sealed at start', async () => {
    mockWarnings({ key_id: '0123456789abcdef', plaintext: 3, unreadable: [], unreadable_totp_accounts: 0 })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('3 stored secrets were found in clear')
    expect(text).toContain('sealed')
    expect(text).not.toContain('cannot be read')
  })

  it('says nothing when every stored secret opens and none was in clear', async () => {
    mockWarnings({ key_id: '0123456789abcdef', plaintext: 0, unreadable: [], unreadable_totp_accounts: 0 })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })

  it('says nothing from a server that predates the field', async () => {
    mockWarnings(undefined)
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})
