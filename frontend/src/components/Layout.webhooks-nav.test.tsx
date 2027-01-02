import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// #157: the docs send an administrator to Admin -> Webhooks. The page is
// admin-only (the API route is behind the webhooks scope and the admin role),
// so the entry sits with the other admin-only items and nobody else sees it.

const router = vi.hoisted(() => ({ pathname: '/dashboard' }))

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: router.pathname } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

import { Layout } from './Layout'

function signInAs(role: User['role']) {
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: 'someone@example.com',
      display_name: 'Someone',
      role,
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

beforeEach(() => {
  router.pathname = '/dashboard'
  vi.restoreAllMocks()
  vi.spyOn(api, 'get').mockImplementation((() =>
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    Promise.resolve({ data: {} })) as any)
})

describe('the Webhooks navigation entry', () => {
  // #594: the hub is one link in the sidebar, to its first tab; Webhooks is a tab
  // of the hub's bar, which is there on every page of the hub.
  it('is a tab of the Integrations bar for an administrator and points at /admin/webhooks', () => {
    signInAs('admin')
    router.pathname = '/admin/api-keys'
    renderWithQuery(<Layout>content</Layout>)

    const bar = screen.getByRole('navigation', { name: 'Integrations pages' })
    expect(within(bar).getByRole('link', { name: 'Webhooks' }).getAttribute('href')).toBe('/admin/webhooks')
  })

  it('has the Integrations link in the sidebar, which opens the hub\'s first tab', () => {
    signInAs('admin')
    renderWithQuery(<Layout>content</Layout>)
    // The link sits in the collapsed Admin item until it is opened.
    fireEvent.click(screen.getByRole('button', { name: 'Admin' }))

    const link = screen.getByRole('link', { name: 'Integrations' })
    expect(link.getAttribute('href')).toBe('/admin/api-keys')
    // Webhooks has no sidebar link of its own.
    expect(screen.queryByRole('link', { name: 'Webhooks' })).toBeNull()
  })

  it.each(['staff', 'user'] as const)('is not offered to a %s', (role) => {
    signInAs(role)
    renderWithQuery(<Layout>content</Layout>)

    expect(screen.queryByRole('link', { name: 'Webhooks' })).toBeNull()
  })
})
