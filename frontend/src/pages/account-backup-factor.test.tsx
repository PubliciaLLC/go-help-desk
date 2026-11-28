import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// An administrator who signs in only through an identity provider and holds no
// password, authenticator or passkey has nothing to confirm with when the
// provider is down. /me says so (`needs_backup_factor`) and the Account page
// tells them how to fix it.

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/account' } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))
vi.mock('@/api/passkeys', async (orig) => {
  const actual = await orig<typeof import('@/api/passkeys')>()
  return { ...actual, listPasskeys: vi.fn().mockResolvedValue([]), browserSupportsPasskeys: vi.fn(() => true) }
})
vi.mock('@/hooks/useSiteBranding', () => ({ useSiteBranding: () => ({ name: 'Help Desk', logoURL: null }) }))

import { AccountPage } from './AccountPage'

const NOTICE = "Add an authenticator app or a passkey, so you can confirm it's you if your identity provider is unavailable."

function signedIn(extra: object) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'ada@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z', ...extra,
    },
  })
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: [] } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('the backup factor notice', () => {
  it('is shown when /me says the account needs one', async () => {
    signedIn({ needs_backup_factor: true })
    renderWithQuery(<AccountPage />)
    const note = await screen.findByRole('note')
    expect(note.textContent).toContain(NOTICE)
  })

  it.each([[{ needs_backup_factor: false }], [{}]])('is not shown for %j', async (extra) => {
    signedIn(extra)
    renderWithQuery(<AccountPage />)
    await screen.findByRole('heading', { name: 'Your account' })
    expect(screen.queryByText(NOTICE)).toBeNull()
  })
})
