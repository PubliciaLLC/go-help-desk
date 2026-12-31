import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

const QUIET = { insecure_secrets: [], attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' } }

function mockWarnings(extra: Record<string, unknown>) {
  return vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({ data: url === '/admin/security-warnings' ? { ...QUIET, ...extra } : {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  ) as any)
}

beforeEach(() => sessionStorage.clear())
afterEach(() => vi.restoreAllMocks())

it('says SAML is insecure while its requests are not signed', async () => {
  mockWarnings({ saml_requests_unsigned: true })
  renderWithQuery(<InsecureConfigBanner isAdmin />)
  const bar = await screen.findByRole('region', { name: 'Server notices' })
  expect(bar.textContent).toContain('SAML is insecure: sign-in requests are not signed')
  expect(bar.className).toContain('bg-danger-soft')
})

it('says nothing once they are', async () => {
  const get = mockWarnings({ saml_requests_unsigned: false })
  renderWithQuery(<InsecureConfigBanner isAdmin />)
  await waitFor(() => expect(get).toHaveBeenCalled())
  expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
})

it('asks for the confirmation once requests are signed', async () => {
  mockWarnings({ saml_signed_unconfirmed: true })
  renderWithQuery(<InsecureConfigBanner isAdmin />)
  const bar = await screen.findByRole('region', { name: 'Server notices' })
  expect(bar.textContent).toContain('SAML is insecure: confirm that your identity provider requires signed requests')
  expect(bar.className).toContain('bg-danger-soft')
})
