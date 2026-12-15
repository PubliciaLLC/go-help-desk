import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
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

  // Review F1: registering the new address at the identity provider changes
  // nothing while the stored one is still sent. The remedy is clearing it, and the
  // banner does that in one click.
  it('does not tell the administrator to register the new address first', async () => {
    mockWarnings({
      oidc_redirect_url_differs: {
        stored: 'https://old.example.com/api/v1/auth/oidc/callback',
        expected: 'https://help.example.com/api/v1/auth/oidc/callback',
      },
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await screen.findByRole('region', { name: 'Server notices' })).textContent ?? ''
    expect(text).not.toMatch(/Register the new one/)
    expect(text).toContain("Use this instance's address")
  })

  it("clears the stored redirect URL with one click on \"Use this instance's address\"", async () => {
    mockWarnings({
      oidc_redirect_url_differs: {
        stored: 'https://old.example.com/api/v1/auth/oidc/callback',
        expected: 'https://help.example.com/api/v1/auth/oidc/callback',
      },
    })
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await userEvent.click(await screen.findByRole('button', { name: 'Details' }))
    await userEvent.click(await screen.findByRole('button', { name: "Use this instance's address" }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/settings', { oidc_redirect_url: '' }))
    // The notice is read again, so it goes when the server stops reporting it.
    await waitFor(() => expect((api.get as unknown as ReturnType<typeof vi.fn>).mock.calls.length).toBeGreaterThan(1))
  })

  it('says why when the redirect URL could not be cleared', async () => {
    mockWarnings({
      oidc_redirect_url_differs: {
        stored: 'https://old.example.com/api/v1/auth/oidc/callback',
        expected: 'https://help.example.com/api/v1/auth/oidc/callback',
      },
    })
    vi.spyOn(api, 'patch').mockRejectedValue(new Error('nope'))
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await userEvent.click(await screen.findByRole('button', { name: 'Details' }))
    await userEvent.click(await screen.findByRole('button', { name: "Use this instance's address" }))
    expect(await screen.findByText(/Could not clear it/)).toBeTruthy()
  })

  it('says nothing when the server reports no OIDC problem', async () => {
    mockWarnings({})
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByText(/OIDC/)).toBeNull()
  })
})
