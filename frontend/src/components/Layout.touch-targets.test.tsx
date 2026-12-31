import { beforeEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { Layout } from './Layout'

// #594: a full finger-height row on a touch screen, for every sidebar link and
// for Sign out. Layout.ticket-views.test.tsx holds the ticket views to it.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/dashboard', search: {} } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, className, onClick }: any) => <a href={to} className={className} onClick={onClick}>{children}</a>,
}))

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: {} } as never)
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})

it('gives every sidebar link and Sign out a 44 px row on a coarse pointer', async () => {
  renderWithQuery(<Layout>page</Layout>)
  const links = screen.getAllByRole('link', { hidden: true }).filter((a) => a.closest('nav'))
  for (const name of ['Dashboard', 'Reports']) {
    expect(links.map((a) => a.textContent)).toContain(name)
  }
  for (const a of links) {
    expect(a.className, a.textContent ?? '').toContain('pointer-coarse:min-h-11')
  }
  for (const b of screen.getAllByRole('button', { name: 'Sign out' })) {
    expect(b.className).toContain('pointer-coarse:h-11')
  }
})
