import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// 1.3.0 request policy. GET /admin/security-warnings now carries two lists an
// administrator who can still sign in needs to see: the origins the origin guard
// refused (so a wrong BASE_URL shows to the one person who can fix it), and the
// webhooks whose signing secret is shorter than the 16 characters the server now
// asks for.

function mockWarnings(extra: Record<string, unknown>) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/security-warnings'
        ? { insecure_secrets: [], attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' }, ...extra }
        : {},
    })) as never)
}

async function notices() {
  return screen.findByRole('region', { name: 'Server notices' })
}

afterEach(() => vi.restoreAllMocks())

describe('origins that were refused', () => {
  it('names the origin, the count and what it means for sign-in', async () => {
    mockWarnings({ origin_refused: [{ received: 'https://help.example.net', kind: 'origin', count: 7, last: '2026-11-28T10:00:00Z' }] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).toContain('Sign-in attempts from https://help.example.net were refused because it is not BASE_URL')
    expect(text).toContain('7 times')
    expect(text).toContain('BASE_URL')
  })

  it('words a Sec-Fetch-Site entry as a request with no Origin header, not as an origin', async () => {
    mockWarnings({
      origin_refused: [
        { received: 'cross-site', kind: 'fetch_site', count: 2, last: '2026-11-28T10:00:00Z' },
        { received: 'same-site', kind: 'fetch_site', count: 1, last: '2026-11-28T10:00:00Z' },
      ],
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).toContain('Cross-site requests with no Origin header were refused')
    expect(text).toContain('Same-site requests with no Origin header were refused')
    expect(text).toContain('1 time')
    expect(text).not.toContain('Sign-in attempts from cross-site')
  })

  it('says the list is a sample, and what was received is not verified', async () => {
    mockWarnings({ origin_refused: [{ received: 'https://a.example', kind: 'origin', count: 1, last: '2026-11-28T10:00:00Z' }] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).toMatch(/sample/i)
    expect(text).toMatch(/last 24 hours/)
    expect(text).toMatch(/not verified/i)
  })

  // What a stranger sends is shown as text and nothing else.
  it('renders markup in a received value as text', async () => {
    const received = 'https://<img src=x onerror=alert(1)>.example'
    mockWarnings({ origin_refused: [{ received, kind: 'origin', count: 1, last: '2026-11-28T10:00:00Z' }] })
    const { container } = renderWithQuery(<InsecureConfigBanner isAdmin />)
    const region = await notices()
    expect(region.textContent).toContain(received)
    expect(container.querySelector('img')).toBeNull()
    expect(document.querySelector('img')).toBeNull()
  })

  it('shows a bidirectional control character visibly instead of letting it reorder the text', async () => {
    const received = 'https://good.example‮moc.live'
    mockWarnings({ origin_refused: [{ received, kind: 'origin', count: 1, last: '2026-11-28T10:00:00Z' }] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const text = (await notices()).textContent ?? ''
    expect(text).not.toContain('‮')
    expect(text).toContain('https://good.example\\u202Emoc.live')
  })

  it('says nothing when none were refused, or the server predates the list', async () => {
    mockWarnings({ origin_refused: [] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})

describe('webhooks with a short signing secret', () => {
  it('names the host, says why, and links to the webhooks page', async () => {
    mockWarnings({ webhook_short_secret: [{ id: 'w-1', host: 'hooks.example.org' }] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const region = await notices()
    expect(region.textContent).toContain('Webhook to hooks.example.org uses a signing secret shorter than 16 characters')
    const link = Array.from(region.querySelectorAll('a')).find((a) => a.getAttribute('href') === '/admin/webhooks')
    expect(link).toBeTruthy()
  })

  it('says webhooks when there are several, each host once as text', async () => {
    mockWarnings({
      webhook_short_secret: [
        { id: 'w-1', host: 'hooks.example.org' },
        { id: 'w-2', host: '<b>x</b>.example' },
      ],
    })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    const region = await notices()
    expect(region.textContent).toContain('Webhooks to hooks.example.org, <b>x</b>.example use a signing secret shorter than 16 characters')
    expect(region.querySelector('b')).toBeNull()
  })

  it('says nothing for an empty list', async () => {
    mockWarnings({ webhook_short_secret: [] })
    renderWithQuery(<InsecureConfigBanner isAdmin />)
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/security-warnings'))
    expect(screen.queryByRole('region', { name: 'Server notices' })).toBeNull()
  })
})
