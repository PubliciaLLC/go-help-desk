import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter,
} from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { Layout } from './Layout'

// #594: Layout puts the hub's tabs above any page that belongs to a hub, from
// the same data the sidebar reads. Real router, so the bar sees real paths.

const HUBS = {
  People: ['Users', 'Groups', 'Roles'],
  Tickets: ['Categories', 'Statuses', 'Tags', 'Custom Fields', 'Canned Responses', 'Routing'],
  Integrations: ['API Keys', 'OAuth Clients', 'Webhooks'],
} as const

const PAGES: [string, keyof typeof HUBS, string][] = [
  ['/admin/users', 'People', 'Users'],
  ['/admin/users/u-1', 'People', 'Users'],
  ['/admin/groups', 'People', 'Groups'],
  ['/admin/roles', 'People', 'Roles'],
  ['/admin/categories', 'Tickets', 'Categories'],
  ['/admin/statuses', 'Tickets', 'Statuses'],
  ['/admin/tags', 'Tickets', 'Tags'],
  ['/admin/custom-fields', 'Tickets', 'Custom Fields'],
  ['/admin/canned-responses', 'Tickets', 'Canned Responses'],
  ['/admin/routing', 'Tickets', 'Routing'],
  ['/admin/api-keys', 'Integrations', 'API Keys'],
  ['/admin/oauth-clients', 'Integrations', 'OAuth Clients'],
  ['/admin/webhooks', 'Integrations', 'Webhooks'],
]

beforeEach(() => {
  window.scrollTo = vi.fn()
  localStorage.clear()
  useAuthStore.setState({
    user: { id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  vi.spyOn(api, 'get').mockImplementation((() => Promise.resolve({ data: {} })) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderAt(path: string, page: React.ReactNode = <h1>The page</h1>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  const root = createRootRoute({ component: Outlet })
  const splat = createRoute({ getParentRoute: () => root, path: '$', component: () => <Layout>{page}</Layout> })
  const router = createRouter({
    routeTree: root.addChildren([splat]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
}

const bar = (hub: string) => screen.findByRole('navigation', { name: `${hub} pages` })

describe('the hub tab bar', () => {
  it.each(PAGES)('%s shows the %s tabs, in order, with %s current', async (path, hub, current) => {
    renderAt(path)
    const nav = await bar(hub)
    const links = within(nav).getAllByRole('link')
    expect(links.map((a) => a.textContent)).toEqual([...HUBS[hub]])
    const marked = links.filter((a) => a.hasAttribute('aria-current'))
    expect(marked.map((a) => a.textContent)).toEqual([current])
    expect(marked[0].getAttribute('aria-current')).toBe(path === '/admin/users/u-1' ? 'true' : 'page')
  })

  it("is a nav named '<Hub> pages' that comes before the page's h1", async () => {
    renderAt('/admin/statuses')
    const nav = await bar('Tickets')
    const h1 = screen.getByRole('heading', { level: 1, name: 'The page' })
    expect(nav.compareDocumentPosition(h1) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(nav.closest('main')).not.toBeNull()
  })

  it('is there while the page shows its spinner', async () => {
    renderAt('/admin/roles', <div role="status">Loading</div>)
    const nav = await bar('People')
    expect(within(nav).getByRole('link', { name: 'Roles' }).getAttribute('aria-current')).toBe('page')
  })

  it('renders each tab once, however many times the sidebar names the same page', async () => {
    renderAt('/admin/webhooks')
    const nav = await bar('Integrations')
    expect(within(nav).getAllByRole('link')).toHaveLength(3)
  })

  it.each([
    '/admin/settings/general', '/admin/settings/email', '/admin/settings/email/templates', '/admin/audit',
    '/dashboard', '/tickets', '/tickets/t-1', '/reports', '/account',
  ])('shows no hub bar on %s', async (path) => {
    renderAt(path)
    await screen.findByRole('heading', { level: 1, name: 'The page' })
    for (const hub of Object.keys(HUBS)) {
      expect(screen.queryByRole('navigation', { name: `${hub} pages` })).toBeNull()
    }
  })
})

// The sidebar's hub link (#594), under the real router: the router sets
// aria-current="page" itself on a prefix match, and the link must say "page"
// only on its own address and "true" on the hub's other pages.
describe('the sidebar hub link', () => {
  const sidebarLink = async (hub: string) => {
    const nav = (await screen.findAllByRole('navigation')).find((n) => n.closest('aside'))!
    return within(nav).getByRole('link', { name: hub, hidden: true })
  }

  it.each([
    ['/admin/users', 'People', 'page'],
    ['/admin/groups', 'People', 'true'],
    ['/admin/users/u-1', 'People', 'true'],
    ['/admin/categories', 'Tickets', 'page'],
    ['/admin/routing', 'Tickets', 'true'],
    ['/admin/api-keys', 'Integrations', 'page'],
    ['/admin/oauth-clients', 'Integrations', 'true'],
  ])('on %s, %s has aria-current=%s', async (path, hub, value) => {
    renderAt(path)
    expect((await sidebarLink(hub)).getAttribute('aria-current')).toBe(value)
  })

  it.each([
    ['/admin/groups', 'Tickets'],
    ['/admin/settings/general', 'People'],
    ['/dashboard', 'Integrations'],
  ])('on %s, %s has no aria-current', async (path, hub) => {
    renderAt(path)
    expect((await sidebarLink(hub)).hasAttribute('aria-current')).toBe(false)
  })

  it('opens the hub\'s first tab', async () => {
    renderAt('/dashboard')
    expect((await sidebarLink('Tickets')).getAttribute('href')).toBe('/admin/categories')
  })
})
