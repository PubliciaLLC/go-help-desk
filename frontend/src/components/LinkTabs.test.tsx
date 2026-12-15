import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter,
} from '@tanstack/react-router'
import { LinkTabs } from './LinkTabs'

// #594: the tab bar behind the hub pages and #674's settings tabs. Run under
// the real router: the focus rule rides on history state, which a mocked Link
// would not carry.

const TABS = [
  { label: 'Users', to: '/admin/users' },
  { label: 'Groups', to: '/admin/groups' },
]

// Each path is its own component, as each admin page renders its own Layout:
// a route change remounts the bar, which is the case the focus rule is for.
function renderAt(path: string, match?: 'exact' | 'prefix', tabs = TABS) {
  const root = createRootRoute({ component: Outlet })
  const page = (p: string) =>
    createRoute({
      getParentRoute: () => root,
      path: p,
      component: () => <LinkTabs label="People pages" tabs={tabs} match={match} />,
    })
  const router = createRouter({
    routeTree: root.addChildren([page('/admin/users'), page('/admin/users/$id'), page('/admin/groups')]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<RouterProvider router={router} />)
  return router
}

let scroll: ReturnType<typeof vi.fn>

beforeEach(() => {
  // jsdom has no scrolling, and the router asks for it on each navigation.
  window.scrollTo = vi.fn()
  scroll = vi.fn()
  Element.prototype.scrollIntoView = scroll as never
})
afterEach(() => {
  // @ts-expect-error jsdom has none; remove the stub
  delete Element.prototype.scrollIntoView
})

describe('LinkTabs', () => {
  it('is a nav with the given name, holding one link per tab, in order', async () => {
    renderAt('/admin/users')
    const nav = await screen.findByRole('navigation', { name: 'People pages' })
    expect(Array.from(nav.querySelectorAll('a')).map((a) => [a.textContent, a.getAttribute('href')])).toEqual([
      ['Users', '/admin/users'], ['Groups', '/admin/groups'],
    ])
  })

  it('marks only the exact address current in exact mode', async () => {
    renderAt('/admin/users/u-1', 'exact')
    const users = await screen.findByRole('link', { name: 'Users' })
    expect(users.getAttribute('aria-current')).toBeNull()
    expect(screen.getByRole('link', { name: 'Groups' }).getAttribute('aria-current')).toBeNull()
  })

  it('marks the tab whose address the page has as current', async () => {
    renderAt('/admin/groups', 'exact')
    const groups = await screen.findByRole('link', { name: 'Groups' })
    expect(groups.getAttribute('aria-current')).toBe('page')
    expect(screen.getByRole('link', { name: 'Users' }).getAttribute('aria-current')).toBeNull()
  })

  it("marks Users current on a user's page in prefix mode, with aria-current=true", async () => {
    renderAt('/admin/users/u-1', 'prefix')
    const users = await screen.findByRole('link', { name: 'Users' })
    expect(users.getAttribute('aria-current')).toBe('true')
    expect(users.className).toContain('text-selected-fg')
    expect(screen.getByRole('link', { name: 'Groups' }).getAttribute('aria-current')).toBeNull()
  })

  it('does not take /admin/users-archive for Users in prefix mode', async () => {
    renderAt('/admin/groups', 'prefix', [{ label: 'Users', to: '/admin/users' }, { label: 'Groups', to: '/admin/groups' }])
    await screen.findByRole('link', { name: 'Users' })
    expect(screen.getByRole('link', { name: 'Users' }).getAttribute('aria-current')).toBeNull()
  })

  it('marks the exact address "page" in prefix mode too', async () => {
    renderAt('/admin/users', 'prefix')
    expect((await screen.findByRole('link', { name: 'Users' })).getAttribute('aria-current')).toBe('page')
  })

  it('following a tab focuses the current tab on the next page', async () => {
    const user = userEvent.setup()
    renderAt('/admin/users')
    await user.click(await screen.findByRole('link', { name: 'Groups' }))
    await waitFor(() => expect(screen.getByRole('link', { name: 'Groups' }).getAttribute('aria-current')).toBe('page'))
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('link', { name: 'Groups' })))
  })

  it('a page opened without the tab\'s state does not take focus', async () => {
    const router = renderAt('/admin/users')
    await screen.findByRole('link', { name: 'Users' })
    await router.navigate({ to: '/admin/groups' })
    await waitFor(() => expect(screen.getByRole('link', { name: 'Groups' }).getAttribute('aria-current')).toBe('page'))
    expect(document.activeElement).toBe(document.body)
  })

  it('a page opened first, by its address, does not take focus', async () => {
    renderAt('/admin/groups')
    await screen.findByRole('link', { name: 'Groups' })
    expect(document.activeElement).toBe(document.body)
  })

  it('scrolls the current tab into view on arrival', async () => {
    renderAt('/admin/groups')
    const groups = await screen.findByRole('link', { name: 'Groups' })
    await waitFor(() => expect(scroll).toHaveBeenCalledWith({ block: 'nearest', inline: 'nearest' }))
    expect(scroll.mock.contexts).toContain(groups)
    expect(scroll.mock.contexts).not.toContain(screen.getByRole('link', { name: 'Users' }))
  })
})
