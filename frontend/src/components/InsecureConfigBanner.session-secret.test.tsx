import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// #891: changing SESSION_SECRET is not only a restart. Secrets stored in the
// database are sealed under it, so the server waits in maintenance mode until
// `server rotate-secrets` has run with the old value. The notice must say so
// and link to the steps. Other insecure values (JWT_SECRET) keep their old text.

// JWT_SECRET signs only OAuth2 access tokens (middleware BearerAuth); sessions
// and the sealed secrets use SESSION_SECRET. So changing it signs nobody out.
const JWT_SENTENCE = 'Changing JWT_SECRET only makes OAuth clients fetch new access tokens; nobody is signed out.'
const STEPS = 'https://gohelpdesk.org/docs/getting-started#change-session-secret'

function mockWarnings(insecure: string[]) {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/security-warnings') {
      return Promise.resolve({
        data: {
          insecure_secrets: insecure,
          attachment_scanning: { policy: 'off', configured: false, reachable: false, effect: '' },
        },
      })
    }
    return Promise.resolve({ data: {} })
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
}

async function openDetails() {
  const bar = await screen.findByRole('region', { name: 'Server notices' })
  fireEvent.click(screen.getByRole('button', { name: /details/i }))
  return bar
}

describe('the insecure SESSION_SECRET notice (#891)', () => {
  it('says that changing SESSION_SECRET needs rotate-secrets, not only a restart', async () => {
    mockWarnings(['SESSION_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain('server rotate-secrets')
    expect(text).toContain('--previous-secret-file')
    expect(text).toContain('Everyone is signed out.')
    expect(text).not.toMatch(/signs everyone out once/)
  })

  it('links to the steps, with the full address visible as the link text', async () => {
    mockWarnings(['SESSION_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const link = within(bar).getByRole('link', { name: STEPS })
    expect(link.getAttribute('href')).toBe(STEPS)
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('keeps the other value named when SESSION_SECRET and JWT_SECRET are both insecure', async () => {
    mockWarnings(['SESSION_SECRET', 'JWT_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toMatch(/SESSION_SECRET and JWT_SECRET are set/)
    expect(text).toContain('server rotate-secrets')
    expect(text).toContain(JWT_SENTENCE)
    expect(text).not.toContain('signs everyone out')
    expect(within(bar).queryByRole('link', { name: STEPS })).not.toBeNull()
  })

  it('leaves JWT_SECRET alone when it is the only insecure value', async () => {
    mockWarnings(['JWT_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain(JWT_SENTENCE)
    expect(text).not.toContain('signs everyone out')
    expect(text).not.toContain('rotate-secrets')
    expect(within(bar).queryByRole('link', { name: STEPS })).toBeNull()
  })
})
