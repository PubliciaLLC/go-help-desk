import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { OIDCSettingsSection } from './OIDCSettingsSection'

function draftOf(stored: Record<string, unknown> = {}) {
  const setStr = vi.fn()
  const draft = {
    has: (k: string) => k in stored,
    bool: (k: string) => stored[k] === true,
    str: (k: string) => (typeof stored[k] === 'string' ? (stored[k] as string) : ''),
    setBool: vi.fn(),
    setStr,
  } as unknown as SettingsDraft
  return Object.assign(draft, { setStrSpy: setStr })
}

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
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    const text = (await screen.findByText(/must be https/)).parentElement?.textContent ?? ''
    expect(text).toContain('discovery document')
    expect(text).toContain('SSL_CERT_FILE')
  })

  it('shows the redirect URL in use', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    expect(await screen.findAllByText('https://help.example.com/api/v1/auth/oidc/callback')).not.toHaveLength(0)
  })

  it('says so when the saved provider is not the one running', async () => {
    mockOIDC({ live: false })
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    expect(await screen.findByText(/not running/)).toBeTruthy()
    expect(screen.getByText(/discovery document was refused/)).toBeTruthy()
    expect(screen.getByText(/every eight hours at most/)).toBeTruthy()
  })

  it('says nothing about it when the provider is running', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    await screen.findByText(/must be https/)
    expect(screen.queryByText(/not running/)).toBeNull()
  })

  it('says nothing about it when OIDC is switched off', async () => {
    mockOIDC({ enabled: false, live: false })
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    await screen.findByText(/must be https/)
    expect(screen.queryByText(/not running/)).toBeNull()
  })
})

// Stage 4: which of the provider's amr and acr values count as a second factor.
// A choice saved with the page's own Save (it is a setting, not part of the
// OIDC form's Save), beside the warning against a hard-coded claim.
describe('MFA at the OIDC provider', () => {
  const LABEL = 'MFA claims from your OIDC provider'

  it('offers the three profiles, with none until one is chosen', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    const select = (await screen.findByLabelText(LABEL)) as HTMLSelectElement
    expect(select.value).toBe('none')
    expect(Array.from(select.options).map((o) => o.value)).toEqual(['none', 'standard', 'factors'])
  })

  it('shows the stored profile', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection draft={draftOf({ oidc_mfa_profile: 'factors' })} />)
    expect(((await screen.findByLabelText(LABEL)) as HTMLSelectElement).value).toBe('factors')
  })

  it('hands the choice to the page draft, and saves nothing itself', async () => {
    mockOIDC()
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: undefined })
    const draft = draftOf()
    renderWithQuery(<OIDCSettingsSection draft={draft} />)
    const select = await screen.findByLabelText(LABEL)
    await userEvent.selectOptions(select, 'standard')
    expect(draft.setStrSpy).toHaveBeenCalledWith('oidc_mfa_profile', 'standard')
    expect(put).not.toHaveBeenCalled()
  })

  it('says what each profile reads, what always counts and what never does', async () => {
    mockOIDC()
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    const help = (await screen.findByText(/always counts/)).textContent ?? ''
    expect(help).toContain('mfa')
    expect(help).toContain('fido')
    expect(help).toContain('https://refeds.org/profile/mfa')
    expect(help).toContain('pwd')
    expect(help).toContain('otp')
    expect(help).toContain('passkey')
  })
})

describe('the OIDC form, saving and failing', () => {
  const save = () => screen.getByRole('button', { name: 'Save OIDC config' })

  it('shows the warning a save answers with, in place of "saved", and clears it on the next', async () => {
    mockOIDC()
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { ok: true, warning: 'W' } })
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    await screen.findByText('Configured')
    await userEvent.click(save())
    expect(await screen.findByText('W')).toBeTruthy()
    expect(screen.queryByText('OIDC config saved.')).toBeNull()

    put.mockResolvedValue({ data: { ok: true } })
    await userEvent.click(save())
    await waitFor(() => expect(screen.queryByText('W')).toBeNull())
    expect(screen.getByText('OIDC config saved.')).toBeTruthy()
  })

  it('refreshes the server notices after a save', async () => {
    mockOIDC()
    vi.spyOn(api, 'put').mockResolvedValue({ data: { ok: true } })
    const { queryClient } = renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
    await screen.findByText('Configured')
    await userEvent.click(save())
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['security-warnings'] }))
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['admin', 'settings'] })
  })

  // An empty form with Save on would switch OIDC off and blank the issuer.
  it('offers no save when the configuration could not be read', async () => {
    const get = vi.spyOn(api, 'get').mockRejectedValue(new Error('down'))
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    expect((await screen.findByRole('alert')).textContent).toContain('OIDC settings')
    expect(screen.queryByRole('button', { name: 'Save OIDC config' })).toBeNull()

    get.mockRestore()
    mockOIDC()
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('button', { name: 'Save OIDC config' })).toBeTruthy()
  })
})
