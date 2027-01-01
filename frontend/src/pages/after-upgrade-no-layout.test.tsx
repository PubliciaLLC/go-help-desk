import { expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { AfterUpgradePage } from './AfterUpgradePage'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/after-upgrade', search: {} } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ children }: any) => <a href="/x">{children}</a>,
}))

// The wizard stands alone: no sidebar to wander off by, and no Sign out.
it('has no app Layout around it', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: {} } as never)
  renderWithQuery(<AfterUpgradePage />)
  await screen.findByRole('heading', { level: 2 })

  expect(screen.queryByRole('navigation')).toBeNull()
  expect(screen.queryByRole('link')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull()
})
