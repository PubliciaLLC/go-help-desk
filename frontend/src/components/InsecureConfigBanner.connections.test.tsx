import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// H6: two warnings in GET /admin/security-warnings, both plain booleans that are
// always present. A server that predates them sends neither, and says nothing.

function mockWarnings(extra: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/security-warnings'
        ? { insecure_secrets: [], attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' }, ...extra }
        : {},
    })) as never)
}

const notices = () => screen.findByRole('region', { name: 'Server notices' })

afterEach(() => vi.restoreAllMocks())

describe('mcp_connections_need_https', () => {
  it('says that connections are on while BASE_URL cannot be used, what that stops, and how to fix it', async () => {
    mockWarnings({ mcp_connections_need_https: true, trusted_proxies_unset: false })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const region = await notices()
    const text = region.textContent ?? ''
    expect(text).toContain('AI assistant connections are on, but BASE_URL cannot be used')
    expect(text).toMatch(/must be https/)
    expect(text).toMatch(/no path/)
    expect(text).toMatch(/cannot connect/)
    expect(text).toMatch(/already made are refused/)
    const link = Array.from(region.querySelectorAll('a')).find((a) => a.getAttribute('href') === '/admin/settings/authentication')
    expect(link).toBeTruthy()
  })

  it('is red: something that was working is refused now', async () => {
    mockWarnings({ mcp_connections_need_https: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    expect((await notices()).innerHTML).toContain('danger')
  })

  it.each([[false], [undefined]])('says nothing when it is %s', async (v) => {
    mockWarnings({ mcp_connections_need_https: v, trusted_proxies_unset: v })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})

describe('trusted_proxies_unset', () => {
  it('says that behind a proxy every request looks alike, and to set TRUSTED_PROXIES', async () => {
    mockWarnings({ trusted_proxies_unset: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).toContain('Connection requests all look like they come from one address')
    expect(text).toContain('TRUSTED_PROXIES')
    expect(text).toMatch(/private address/)
    expect(text).toMatch(/limits/i)
    expect(text).toMatch(/everyone together/)
  })

  it('is amber, not red', async () => {
    mockWarnings({ trusted_proxies_unset: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const html = (await notices()).innerHTML
    expect(html).toContain('warning')
    expect(html).not.toContain('bg-danger-soft')
  })

  it('both at once are two notices', async () => {
    mockWarnings({ mcp_connections_need_https: true, trusted_proxies_unset: true })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).toContain('BASE_URL cannot be used')
    expect(text).toContain('TRUSTED_PROXIES')
  })
})

it('asks nobody who is not an administrator', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({ data: {} } as never)
  renderWithQuery(<InsecureConfigBanner isAdmin={false} />)
  await new Promise((r) => setTimeout(r, 20))
  expect(get).not.toHaveBeenCalled()
})
