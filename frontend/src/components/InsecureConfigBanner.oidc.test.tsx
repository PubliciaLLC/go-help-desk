import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// Stage 3: a stored http OIDC issuer keeps working and is warned about, and so
// is a stored redirect URL that is not the one BASE_URL gives.

function mockWarnings(extra: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/security-warnings') {
      return Promise.resolve({
        data: {
          insecure_secrets: [],
          attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' },
          ...extra,
        },
      })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

afterEach(() => vi.restoreAllMocks())

describe('the OIDC warnings', () => {
  it('names an issuer that is not https and what to do', async () => {
    mockWarnings({ oidc_issuer_http: { problem: 'http_url' } })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('OIDC issuer URL is not https')
    expect(text).toContain('client secret')
    expect(text).toContain('System → Authentication → OIDC')
  })

  it('shows the stored and the expected redirect URL as text', async () => {
    mockWarnings({
      oidc_redirect_url_differs: {
        stored: 'https://old.example.com/api/v1/auth/oidc/callback',
        expected: 'https://help.example.com/api/v1/auth/oidc/callback',
      },
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).toContain('OIDC redirect URL')
    expect(text).toContain('https://old.example.com/api/v1/auth/oidc/callback')
    expect(text).toContain('https://help.example.com/api/v1/auth/oidc/callback')
  })

  it('says nothing when the server reports no OIDC problem', async () => {
    mockWarnings({})
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByText(/OIDC/)).toBeNull()
  })
})
