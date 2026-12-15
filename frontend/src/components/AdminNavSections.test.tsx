import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, within, act } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import type { User } from '@/api/types'

// The admin sidebar is one expanding "Admin" item. Inside it People, Tickets
// and Integrations are one link each (#594: their pages are tabs above each
// page), then System is one collapsible section of nine links (#674). The pages
// and URLs are unchanged; only where the links sit is. Audit Log is
// administrators only (the server refuses staff), so it is in System and
// nowhere else.

const router = vi.hoisted(() => ({ pathname: '/dashboard' }))

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: router.pathname } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, search, children, ...rest }: any) => (
    <a href={search ? `${to}?${new URLSearchParams(search).toString()}` : to} {...rest}>{children}</a>
  ),
}))

import { Layout } from './Layout'

const STORAGE_KEY = 'ghd.admin-nav-open'

const HUBS = [
  { name: 'People', links: [['Users', '/admin/users'], ['Groups', '/admin/groups'], ['Roles', '/admin/roles']] },
  {
    name: 'Tickets',
    links: [
      ['Categories', '/admin/categories'], ['Statuses', '/admin/statuses'], ['Tags', '/admin/tags'],
      ['Custom Fields', '/admin/custom-fields'], ['Canned Responses', '/admin/canned-responses'], ['Routing', '/admin/routing'],
    ],
  },
  {
    name: 'Integrations',
    links: [['API Keys', '/admin/api-keys'], ['OAuth Clients', '/admin/oauth-clients'], ['Webhooks', '/admin/webhooks']],
  },
] as const

// The same list as plain tuples, for the cases that map over every page.
const HUB_PAGES: readonly { name: string; links: readonly (readonly [string, string])[] }[] = HUBS

const SYSTEM = {
  name: 'System',
  links: [
    ['General', '/admin/settings/general'], ['Features', '/admin/settings/features'],
    ['Branding', '/admin/settings/branding'], ['Email', '/admin/settings/email'],
    ['File Attachments', '/admin/settings/attachments'], ['Guest Access', '/admin/settings/guest-access'],
    ['Authentication', '/admin/settings/authentication'], ['Privacy', '/admin/settings/privacy'],
    ['Audit Log', '/admin/audit'],
  ],
} as const

// A hub's sidebar link opens its first tab.
const HUB_LINKS = HUBS.map((h) => [h.name, h.links[0][1]] as const)

function signInAs(role: User['role']) {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'someone@example.com', display_name: 'Someone', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
}

function renderAt(pathname: string, role: User['role'] = 'admin') {
  router.pathname = pathname
  signInAs(role)
  return renderWithQuery(<Layout>content</Layout>)
}

// hidden: true because System's heading is itself inside the Admin panel,
// which is hidden while Admin is closed. State is read off aria-expanded.
const heading = (name: string) => screen.getByRole('button', { name, hidden: true })
const isOpen = (name: string) => heading(name).getAttribute('aria-expanded') === 'true'
const adminOpen = () => isOpen('Admin')
// System is the one section left; the hubs are links, not sections.
const openSections = () => (isOpen(SYSTEM.name) ? [SYSTEM.name] : [])
// What a person can see: a section counts only while Admin is open too.
const visibleSections = () => (adminOpen() ? openSections() : [])

// A closed panel stays in the document (aria-controls must resolve) but is
// hidden, so it is read by id rather than through the accessibility tree.
function panelOf(name: string) {
  const id = heading(name).getAttribute('aria-controls')
  const panel = id ? document.getElementById(id) : null
  if (!panel) throw new Error(`no panel for ${name}`)
  return panel
}
const linksIn = (panel: HTMLElement) =>
  within(panel).queryAllByRole('link', { hidden: true }).map((a) => [a.textContent, a.getAttribute('href')])

let getItem: ReturnType<typeof vi.spyOn> | undefined

beforeEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
  getItem = undefined
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  vi.spyOn(api, 'get').mockImplementation((() => Promise.resolve({ data: {} })) as any)
})

afterEach(() => {
  router.pathname = '/dashboard'
})

describe('structure', () => {
  it('has Admin, then System inside it, each controlling the panel that holds its entries', () => {
    renderAt('/dashboard')

    const buttons = screen.getAllByRole('button', { hidden: true }).filter((b) => b.hasAttribute('aria-controls'))
    expect(buttons.map((b) => b.textContent)).toEqual(['Admin', 'System'])
    for (const b of buttons) expect(b.getAttribute('aria-expanded')).not.toBeNull()

    // Nesting is what the indentation draws: System sits in Admin's panel, its
    // links in its own.
    const adminPanel = panelOf('Admin')
    expect(adminPanel.contains(heading('System'))).toBe(true)
    expect(panelOf('System').contains(heading('System'))).toBe(false)
    expect(adminPanel.contains(panelOf('System'))).toBe(true)
    expect(linksIn(panelOf('System'))).toEqual(SYSTEM.links.map(([label, href]) => [label, href]))
  })

  it('holds People, Tickets and Integrations as links, then the System section', () => {
    renderAt('/dashboard')
    const adminPanel = panelOf('Admin')
    // Document order inside Admin: three links, then System's heading and its links.
    const inOrder = Array.from(adminPanel.querySelectorAll('a, button')).map((e) => e.textContent)
    expect(inOrder.slice(0, 4)).toEqual(['People', 'Tickets', 'Integrations', 'System'])
    // The hub links are not inside a collapsible panel of their own.
    const hubLinks = within(adminPanel).getAllByRole('link', { hidden: true }).slice(0, 3)
    for (const a of hubLinks) expect(panelOf('System').contains(a)).toBe(false)
    expect(hubLinks.map((a) => [a.textContent, a.getAttribute('href')])).toEqual(HUB_LINKS.map(([n, h]) => [n, h]))
  })

  it('puts Admin after Dashboard, Tickets and Reports, and keeps no Audit Log entry outside it', () => {
    renderAt('/dashboard')
    const nav = document.querySelector('nav') as HTMLElement
    const outside = Array.from(nav.querySelectorAll('a')).filter((a) => !panelOf('Admin').contains(a))
    expect(outside.map((a) => a.textContent)).toEqual([
      'Dashboard', 'Assigned to Me', "My Group's Tickets", 'Available', 'Search', 'Reports',
    ])
  })

  // Email Templates left Integrations for the Email settings page (#674). The
  // hubs' pages are in each hub's tab bar, so each hub is rendered on its first
  // page and its bar read; with System's nine that is every admin page, once.
  it('keeps every admin page at the same URL, once each', () => {
    const all: [string | null, string | null][] = []
    for (const h of HUBS) {
      const { unmount } = renderAt(h.links[0][1])
      const bar = screen.getByRole('navigation', { name: `${h.name} pages` })
      all.push(...within(bar).getAllByRole('link').map((a): [string | null, string | null] => [a.textContent, a.getAttribute('href')]))
      unmount()
    }
    renderAt('/dashboard')
    all.push(...linksIn(panelOf('System')).map((l): [string | null, string | null] => [l[0], l[1]]))
    expect(all).toHaveLength(21)
    const expected: (readonly [string, string])[] = [...HUB_PAGES.flatMap((h) => h.links), ...SYSTEM.links]
    expect(all.map(([, href]) => href).sort()).toEqual(expected.map(([, href]) => href).sort())
  })

  it('opens and closes the System panel with its heading', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    expect(panelOf('Admin').hidden).toBe(true)
    expect(panelOf('System').hidden).toBe(true)

    await user.click(heading('Admin'))
    expect(panelOf('Admin').hidden).toBe(false)
    expect(panelOf('System').hidden).toBe(true)
    // The hub links are in Admin's panel, so they show with it.
    expect(screen.getByRole('link', { name: 'People' })).toBeTruthy()

    await user.click(heading('System'))
    expect(isOpen('System')).toBe(true)
    expect(panelOf('System').hidden).toBe(false)
    expect(screen.getByRole('link', { name: 'General' })).toBeTruthy()

    await user.click(heading('System'))
    expect(isOpen('System')).toBe(false)
    expect(screen.queryByRole('link', { name: 'General' })).toBeNull()
    expect(screen.getByRole('link', { name: 'People' })).toBeTruthy()

    await user.click(heading('Admin'))
    expect(screen.queryByRole('button', { name: 'System' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'People' })).toBeNull()
  })
})

// The hub links (#594): one link per hub, to its first tab, current on any page
// of the hub.
describe('the hub links', () => {
  const hubLink = (name: string) => within(panelOf('Admin')).getByRole('link', { name, hidden: true })
  const isCurrent = (name: string) => hubLink(name).className.includes('text-selected-fg')

  it.each(HUB_LINKS)('%s points at its first tab, %s', (name, href) => {
    renderAt('/dashboard')
    expect(hubLink(name).getAttribute('href')).toBe(href)
  })

  it.each(HUB_PAGES.flatMap((h) => h.links.map(([label, href]) => [h.name, label, href] as const)))(
    'is current for %s, and only for it, on the %s page (%s)',
    (hub, _label, href) => {
      renderAt(href)
      expect(HUBS.filter((h) => isCurrent(h.name)).map((h) => h.name)).toEqual([hub])
    },
  )

  it("is current for People on a user's page", () => {
    renderAt('/admin/users/u-123')
    expect(isCurrent('People')).toBe(true)
    expect(isCurrent('Tickets')).toBe(false)
  })

  it.each(['/dashboard', '/admin/settings/general', '/admin/audit', '/admin/users-archive'])('is current for no hub on %s', (path) => {
    renderAt(path)
    expect(HUBS.filter((h) => isCurrent(h.name))).toEqual([])
  })

  // The link marks the current set, not the page itself, except on its own
  // address.
  it.each([
    ['/admin/users', 'People', 'page'],
    ['/admin/groups', 'People', 'true'],
    ['/admin/users/u-123', 'People', 'true'],
    ['/admin/categories', 'Tickets', 'page'],
    ['/admin/routing', 'Tickets', 'true'],
    ['/admin/api-keys', 'Integrations', 'page'],
    ['/admin/webhooks', 'Integrations', 'true'],
  ])('on %s the %s link has aria-current=%s, and the other hub links have none', (path, hub, value) => {
    renderAt(path)
    expect(hubLink(hub).getAttribute('aria-current')).toBe(value)
    for (const [name] of HUB_LINKS) if (name !== hub) expect(hubLink(name).hasAttribute('aria-current')).toBe(false)
  })

  it('brings the hub link into view when navigation moves to its hub', () => {
    const scroll = vi.fn()
    Object.defineProperty(Element.prototype, 'scrollIntoView', { value: scroll, configurable: true, writable: true })
    try {
      const { rerender } = renderAt('/dashboard')
      scroll.mockClear()
      router.pathname = '/admin/webhooks'
      rerender(<Layout>content</Layout>)
      const names = scroll.mock.contexts.map((c) => (c as HTMLElement).textContent)
      expect(names).toContain('Integrations')
    } finally {
      delete (Element.prototype as Partial<Element>).scrollIntoView
    }
  })
})

describe('what is open', () => {
  it('is nothing on a page outside the admin sections', () => {
    renderAt('/dashboard')
    expect(adminOpen()).toBe(false)
    expect(openSections()).toEqual([])
    expect(panelOf('Admin').hidden).toBe(true)
  })

  // On a hub page Admin is open and System is closed: the hubs' pages are the
  // page's own tabs, so the sidebar has no section to open for them.
  it.each(HUB_PAGES.flatMap((h) => h.links.map(([label, href]) => [h.name, label, href] as const)))(
    'is Admin open and System closed when the page is a %s page, %s (%s)',
    (_hub, _label, href) => {
      renderAt(href)
      expect(adminOpen()).toBe(true)
      expect(openSections()).toEqual([])
    },
  )

  it.each(SYSTEM.links)('is Admin and System when the page is %s (%s)', (_label, href) => {
    renderAt(href)
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual(['System'])
  })

  it('marks Email as the current link on the Templates address, and System stays open', () => {
    renderAt('/admin/settings/email/templates')
    expect(openSections()).toEqual(['System'])
    expect(screen.getByRole('link', { name: 'Email' }).className).toContain('text-selected-fg')
    expect(screen.getByRole('link', { name: 'General' }).className).not.toContain('text-selected-fg')
  })

  // The System section has nine links and can be taller than a 768px screen
  // allows, so its current link must be brought into view on navigation.
  it('brings the current link into view when navigation moves to it', () => {
    const scroll = vi.fn()
    Object.defineProperty(Element.prototype, 'scrollIntoView', { value: scroll, configurable: true, writable: true })
    try {
      const { rerender } = renderAt('/dashboard')
      scroll.mockClear()

      router.pathname = '/admin/settings/privacy'
      rerender(<Layout>content</Layout>)
      expect(scroll).toHaveBeenCalledTimes(1)
      expect((scroll.mock.contexts[0] as unknown as HTMLElement).textContent).toBe('Privacy')
      expect(scroll).toHaveBeenCalledWith({ block: 'nearest' })
    } finally {
      delete (Element.prototype as Partial<Element>).scrollIntoView
    }
  })

  it('follows a sub-page of an admin page', () => {
    renderAt('/admin/users/u-123')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual([])
  })

  it('opens Admin and the section of the page navigated to, and closes what only the last page had open', () => {
    const { rerender } = renderAt('/dashboard')
    expect(visibleSections()).toEqual([])

    router.pathname = '/admin/tags'
    rerender(<Layout>content</Layout>)
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual([])

    router.pathname = '/admin/settings/privacy'
    rerender(<Layout>content</Layout>)
    expect(openSections()).toEqual(['System'])

    router.pathname = '/admin/webhooks'
    rerender(<Layout>content</Layout>)
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual([])

    router.pathname = '/dashboard'
    rerender(<Layout>content</Layout>)
    expect(adminOpen()).toBe(false)
    expect(openSections()).toEqual([])
  })

  it('opens a section again when a page links to another page in it that the visitor had closed', async () => {
    const user = userEvent.setup()
    const { rerender } = renderAt('/admin/settings/general')
    await user.click(heading('System'))
    expect(isOpen('System')).toBe(false)

    router.pathname = '/admin/settings/privacy'
    rerender(<Layout>content</Layout>)
    expect(isOpen('System')).toBe(true)
  })

  it('opens Admin again on navigation when the visitor had closed it', async () => {
    const user = userEvent.setup()
    const { rerender } = renderAt('/admin/users')
    await user.click(heading('Admin'))
    expect(adminOpen()).toBe(false)
    // In the sidebar: the page's own hub tab bar (#594) has a Users link too.
    expect(within(panelOf('Admin')).queryByRole('link', { name: 'People' })).toBeNull()

    router.pathname = '/admin/roles'
    rerender(<Layout>content</Layout>)
    expect(adminOpen()).toBe(true)
    expect(within(panelOf('Admin')).getByRole('link', { name: 'People' })).toBeTruthy()
  })

  it('lets the visitor close the current section, and leaves it closed until the next navigation', async () => {
    const user = userEvent.setup()
    renderAt('/admin/settings/general')
    expect(openSections()).toEqual(['System'])
    await user.click(heading('System'))
    expect(openSections()).toEqual([])
    expect(adminOpen()).toBe(true)
  })

  // Deleted in #594: "opens one section at a time: opening one closes the one
  // that was open". System is the only section left, so there is no second one
  // to close. The accordion code stays (it is how System opens); nothing
  // special-cases the missing second section.

  it('closes System, which the visitor opened, when navigation lands on a hub page', async () => {
    const user = userEvent.setup()
    const { rerender } = renderAt('/admin/users')
    expect(openSections()).toEqual([])
    await user.click(heading('System'))
    expect(openSections()).toEqual(['System'])

    router.pathname = '/admin/groups'
    rerender(<Layout>content</Layout>)
    expect(openSections()).toEqual([])
    expect(adminOpen()).toBe(true)
  })

  it('keeps the open section as it was when Admin is closed and opened again', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    await user.click(heading('Admin'))
    await user.click(heading('System'))
    await user.click(heading('Admin'))
    await user.click(heading('Admin'))
    expect(openSections()).toEqual(['System'])
  })
})

describe('keyboard', () => {
  it('reaches Admin, then the three hub links, then System with Tab, and Enter and Space toggle them', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')

    // The hub links and System are inside a closed Admin, so they are reached once it is open.
    for (let i = 0; i < 10 && document.activeElement !== heading('Admin'); i++) await user.tab()
    expect(document.activeElement).toBe(heading('Admin'))
    await user.keyboard('{Enter}')
    expect(adminOpen()).toBe(true)

    const seen: string[] = []
    for (let i = 0; i < 40 && seen.length < 4; i++) {
      await user.tab()
      const el = document.activeElement
      if (panelOf('Admin').contains(el)) seen.push(el?.textContent ?? '')
    }
    expect(seen).toEqual(['People', 'Tickets', 'Integrations', 'System'])

    expect(document.activeElement).toBe(heading('System'))
    await user.keyboard('{Enter}')
    expect(isOpen('System')).toBe(true)
    await user.keyboard(' ')
    expect(isOpen('System')).toBe(false)
    heading('Admin').focus()
    await user.keyboard(' ')
    expect(adminOpen()).toBe(false)
  })

  it("does not put a closed panel's links in the tab order", async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    for (let i = 0; i < 30; i++) {
      await user.tab()
      expect(document.activeElement?.getAttribute('href') ?? '').not.toMatch(/^\/admin\//)
      expect(['People', 'Tickets', 'Integrations', 'System']).not.toContain(document.activeElement?.textContent)
    }
  })
})

describe('visibility by role', () => {
  const linkNames = () => screen.queryAllByRole('link').map((a) => a.textContent)

  // The 21 pages: nine through System, twelve through the tab bars of the three
  // hub links (the "keeps every admin page at the same URL" case reads those).
  it('admin: the three hub links and the nine System links are reachable through Admin, Audit Log among them, under System', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    await user.click(heading('Admin'))
    await user.click(heading('System'))
    const names = linkNames()
    expect(names.slice(0, 5)).toEqual(['Dashboard', 'Assigned to Me', "My Group's Tickets", 'Available', 'Search'])
    for (const [name, href] of HUB_LINKS) {
      expect(names.filter((n) => n === name), name).toHaveLength(1)
      expect(within(panelOf('Admin')).getByRole('link', { name }).getAttribute('href')).toBe(href)
    }
    for (const [label, href] of SYSTEM.links) {
      expect(names.filter((n) => n === label), label).toHaveLength(1)
      expect(within(panelOf('System')).getByRole('link', { name: label }).getAttribute('href')).toBe(href)
    }
    expect(names).toContain('Audit Log')
    expect(within(panelOf('System')).getByRole('link', { name: 'Audit Log' })).toBeTruthy()
  })

  // Audit Log is administrators only. Staff have the history on each ticket.
  it.each(['staff', 'user'] as const)('%s: Dashboard and Tickets (and Reports for staff), no Admin, no Audit Log', (role) => {
    renderAt('/dashboard', role)

    // Staff see the Tickets views (#676); a requester keeps the one link.
    const tickets = role === 'staff'
      ? [['Assigned to Me', '/tickets?view=me'], ["My Group's Tickets", '/tickets?view=groups'], ['Search', '/tickets?view=search']]
      : [['Tickets', '/tickets']]
    // Reports (#131) is for staff and administrators.
    const reports = role === 'staff' ? [['Reports', '/reports']] : []
    expect(screen.queryAllByRole('link', { hidden: true }).map((a) => [a.textContent, a.getAttribute('href')])).toEqual([
      ['Dashboard', '/dashboard'],
      ...tickets,
      ...reports,
      ['Your account', '/account'],
    ])
    expect(document.querySelectorAll('[aria-controls]')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Admin', hidden: true })).toBeNull()
    expect(screen.queryByRole('button', { name: 'System', hidden: true })).toBeNull()
    // By address: a requester's own Tickets link is not the Tickets hub's.
    for (const [, href] of HUB_LINKS) expect(document.querySelector(`a[href="${href}"]`)).toBeNull()
    expect(screen.queryByRole('link', { name: 'Audit Log', hidden: true })).toBeNull()
  })

  it('staff on the Audit Log page see no Admin menu either', () => {
    renderAt('/admin/audit', 'staff')
    expect(document.querySelectorAll('[aria-controls]')).toHaveLength(0)
    expect(screen.queryByRole('link', { name: 'Audit Log', hidden: true })).toBeNull()
  })
})

describe('remembered state', () => {
  it('writes the section the visitor opened, and nothing for what only the current page opened', async () => {
    const user = userEvent.setup()
    renderAt('/admin/users')
    expect(localStorage.getItem(STORAGE_KEY)).toBeNull()

    await user.click(heading('System'))
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual(['system'])
  })

  it('remembers Admin when the visitor opens it, and System beside it', async () => {
    const user = userEvent.setup()
    renderAt('/dashboard')
    await user.click(heading('Admin'))
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual(['admin'])
    await user.click(heading('System'))
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual(['admin', 'system'])
  })

  it('opens the remembered Admin and section where no section is current', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['admin', 'system']))
    renderAt('/dashboard')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual(['System'])
  })

  it('lets a hub page win over the remembered System: Admin is open and System is closed there', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['admin', 'system']))
    renderAt('/admin/users')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual([])
  })

  it('returns to the remembered state when navigation leaves the admin pages', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['admin', 'system']))
    const { rerender } = renderAt('/admin/users')
    router.pathname = '/dashboard'
    rerender(<Layout>content</Layout>)
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual(['System'])
  })

  it('keeps a remembered section shut away while Admin itself is closed', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['system']))
    renderAt('/dashboard')
    expect(adminOpen()).toBe(false)
    expect(visibleSections()).toEqual([])
  })

  it('forgets what the visitor closed', async () => {
    const user = userEvent.setup()
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['admin', 'system']))
    renderAt('/dashboard')
    await user.click(heading('System'))
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual(['admin'])
    await user.click(heading('Admin'))
    expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual([])
  })

  // Deleted in #594: "does not forget the remembered section when the visitor
  // closes the current page's". It needed a current page's section that was not
  // the remembered one; with System the only section, the two are the same.

  // Earlier builds stored people, tickets and integrations as open sections, up
  // to all of them. They are links now, so those ids are not sections and are
  // ignored, and what Admin itself and System had remembered is kept.
  it.each([
    ['one of the old sections beside Admin', ['admin', 'people'], true, false],
    ['several old sections and System', ['admin', 'integrations', 'system'], true, true],
    ['two old sections without Admin', ['people', 'tickets'], false, false],
    ['an old section and System, without Admin', ['tickets', 'system'], false, true],
  ])('ignores the ids of the sections that are hubs now: %s', (_name, ids, admin, system) => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(ids))
    renderAt('/dashboard')
    expect(adminOpen()).toBe(admin)
    expect(isOpen('System')).toBe(system)
  })

  it.each(['not json', '{"a":1}', '"people"', '[1,null,{}]'])('ignores a stored value of %s', (junk) => {
    localStorage.setItem(STORAGE_KEY, junk)
    renderAt('/admin/settings/general')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual(['System'])
  })

  it('ignores a remembered entry that no longer exists', () => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(['billing', 'admin', 'system']))
    renderAt('/dashboard')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual(['System'])
  })

  it('still works when storage cannot be read or written', async () => {
    const user = userEvent.setup()
    getItem = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })

    renderAt('/admin/users')
    expect(adminOpen()).toBe(true)
    expect(openSections()).toEqual([])

    await act(async () => { await user.click(heading('System')) })
    expect(openSections()).toEqual(['System'])
    await act(async () => { await user.click(heading('Admin')) })
    expect(adminOpen()).toBe(false)
    expect(getItem).toHaveBeenCalled()
  })
})
