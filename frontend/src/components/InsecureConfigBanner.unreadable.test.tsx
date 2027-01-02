import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// A security setting that cannot be read is enforced strictly; administrators
// are told, and can store what is enforced.

afterEach(() => vi.restoreAllMocks())

function mockWarnings(unreadable_settings: unknown) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/security-warnings') {
      return Promise.resolve({ data: { insecure_secrets: [], unreadable_settings } })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

describe('the unreadable settings notice', () => {
  it('names them and saves the enforced values', async () => {
    mockWarnings([
      { key: 'mfa_enabled', value: true, saveable: true },
      { key: 'allowed_email_domains', value: null, saveable: false },
      { key: 'password_rehash_started_at', value: '1970-01-01T00:00:00Z', saveable: false },
    ])
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined })
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const region = await screen.findByRole('region', { name: 'Server notices' })
    await userEvent.click(screen.getByRole('button', { name: /details/i }))
    expect(region.textContent).toContain('mfa_enabled, allowed_email_domains, password_rehash_started_at')
    await userEvent.click(screen.getByRole('button', { name: 'Save the values now enforced' }))
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/admin/settings', { mfa_enabled: true }))
  })

  it('offers no button when only a setting the server keeps is unreadable', async () => {
    mockWarnings([{ key: 'password_rehash_started_at', value: '1970-01-01T00:00:00Z', saveable: false }])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const region = await screen.findByRole('region', { name: 'Server notices' })
    await userEvent.click(screen.getByRole('button', { name: /details/i }))
    expect(region.textContent).toContain('password_rehash_started_at')
    expect(region.textContent).toContain('corrected in the database')
    expect(screen.queryByRole('button', { name: 'Save the values now enforced' })).toBeNull()
  })

  it('is absent when every setting is readable', async () => {
    mockWarnings([])
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})
