import { afterEach, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { WebhooksPage } from './WebhooksPage'

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/webhooks' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

afterEach(() => vi.restoreAllMocks())

// The page is where a receiver's author learns which header to verify and what
// it covers, so the words are the contract.
it('says which signature header covers what, and that the old one is deprecated', async () => {
  vi.spyOn(api, 'get').mockImplementation(((url: string) => Promise.resolve({ data: url === '/site' ? {} : [] })) as never)
  renderWithQuery(<WebhooksPage />)
  const heading = await screen.findByRole('heading', { level: 1, name: 'Webhooks' })
  expect(heading.nextElementSibling?.textContent).toContain(
    'When a secret is set, each delivery is signed with it: X-GHD-Signature-V2 covers X-GHD-Timestamp, X-GHD-Delivery and the body. ' +
      'The older X-GHD-Signature covers the body only and is deprecated. A secret is never shown again once saved.',
  )
})
