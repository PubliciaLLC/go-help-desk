import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { InsecureConfigBanner } from './InsecureConfigBanner'

// #891: changing SESSION_SECRET is not only a restart. Secrets saved in the
// database are sealed under it, so if any exist the server waits in maintenance
// mode until `server rotate-secrets` has run with the old value. The notice says
// so, states what each example value really exposes, and links to the steps.
// JWT_SECRET is named only when it is one of the insecure values.

// JWT_SECRET signs only OAuth2 access tokens (middleware BearerAuth); sessions
// and the sealed secrets use SESSION_SECRET. So changing it signs nobody out.
const JWT_SENTENCE = 'Changing JWT_SECRET only makes OAuth clients fetch new access tokens; nobody is signed out.'
const SESSION_IMPACT = 'Anyone who knows SESSION_SECRET can forge sign-in sessions'
const JWT_IMPACT = 'Anyone who knows JWT_SECRET can forge OAuth access tokens'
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
  it('keeps the old value, and says the maintenance wait applies only if secrets are saved', async () => {
    mockWarnings(['SESSION_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain('Keep the old value.')
    expect(text).toContain('If any secret is saved in the database, it is sealed under the old SESSION_SECRET')
    expect(text).toContain('server rotate-secrets --confirm')
    expect(text).toContain('--previous-secret-file')
    expect(text).toContain('Everyone is signed out.')
    expect(text).not.toMatch(/signs everyone out once/)
    expect(text).not.toContain('JWT_SECRET')
  })

  it('states the impact of SESSION_SECRET truthfully, not a blanket forgery claim', async () => {
    mockWarnings(['SESSION_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain(SESSION_IMPACT)
    expect(text).toContain('anyone with a copy of the database can read the secrets stored in it')
    expect(text).not.toContain('API tokens')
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

  it('names both values, each with its own impact, when SESSION_SECRET and JWT_SECRET are both insecure', async () => {
    mockWarnings(['SESSION_SECRET', 'JWT_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toMatch(/SESSION_SECRET and JWT_SECRET are set/)
    expect(text).toContain('server rotate-secrets --confirm')
    expect(text).toContain(SESSION_IMPACT)
    expect(text).toContain(JWT_IMPACT)
    expect(text).toContain(JWT_SENTENCE)
    expect(text).not.toContain('signs everyone out')
    expect(within(bar).queryByRole('link', { name: STEPS })).not.toBeNull()
  })

  it('leaves JWT_SECRET alone when it is the only insecure value', async () => {
    mockWarnings(['JWT_SECRET'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain(JWT_IMPACT)
    expect(text).toContain(JWT_SENTENCE)
    expect(text).not.toContain('signs everyone out')
    expect(text).not.toContain('rotate-secrets')
    expect(text).not.toContain('Keep the old value')
    expect(within(bar).queryByRole('link', { name: STEPS })).toBeNull()
  })

  it('prints the JWT_SECRET sentence only for JWT_SECRET, not for another name', async () => {
    mockWarnings(['SESSION_SECRET', 'CSRF_KEY'])
    renderWithQuery(<InsecureConfigBanner isAdmin />)

    const bar = await openDetails()
    const text = bar.textContent ?? ''
    expect(text).toContain(SESSION_IMPACT)
    expect(text).not.toContain('CSRF_KEY signs')
    expect(text).not.toContain('OAuth clients fetch new access tokens')
  })
})
