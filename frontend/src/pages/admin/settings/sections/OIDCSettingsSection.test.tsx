import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { OIDCSettingsSection } from './OIDCSettingsSection'

// Stage 3: the issuer must be https, a save whose provider cannot be loaded is
// refused, and the form says what is running and what is not.

function mockOIDC(over: Record<string, unknown> = {}) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/oidc') {
      return Promise.resolve({
        data: {
          enabled: true,
          issuer_url: 'https://login.example.com',
          client_id: 'cid',
          client_secret: '',
          redirect_url: 'https://help.example.com/api/v1/auth/oidc/callback',
          configured: true,
          live: true,
          ...over,
        },
      })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

afterEach(() => vi.restoreAllMocks())

describe('the OIDC settings form', () => {
  it('says the issuer must be https and how a private CA is trusted', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection />)
    const text = (await screen.findByText(/must be https/)).parentElement?.textContent ?? ''
    expect(text).toContain('discovery document')
    expect(text).toContain('SSL_CERT_FILE')
  })

  it('shows the redirect URL in use', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection />)
    expect(await screen.findAllByText('https://help.example.com/api/v1/auth/oidc/callback')).not.toHaveLength(0)
  })

  it('says so when the saved provider is not the one running', async () => {
    mockOIDC({ live: false })
    renderWithQuery(<OIDCSettingsSection />)
    expect(await screen.findByText(/not running/)).toBeTruthy()
    expect(screen.getByText(/discovery document was refused/)).toBeTruthy()
    expect(screen.getByText(/every eight hours at most/)).toBeTruthy()
  })

  it('says nothing about it when the provider is running', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection />)
    await screen.findByText(/must be https/)
    expect(screen.queryByText(/not running/)).toBeNull()
  })

  it('says nothing about it when OIDC is switched off', async () => {
    mockOIDC({ enabled: false, live: false })
    renderWithQuery(<OIDCSettingsSection />)
    await screen.findByText(/must be https/)
    expect(screen.queryByText(/not running/)).toBeNull()
  })
})
