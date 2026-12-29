import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'

// Bulk status changes touch only what is on screen; Enter in the search box
// opens a ticket named by its number; a search still running says so.

const router = vi.hoisted(() => ({
  search: {} as Record<string, unknown>,
  listeners: new Set<() => void>(),
  opened: [] as string[],
}))
vi.mock('@tanstack/react-router', async () => {
  const React = await import('react')
  // One function for the life of the page, as the real router gives.
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const navigate = (o: any) => {
    if (o.params) return void router.opened.push(o.params.id)
    router.search = typeof o.search === 'function' ? o.search(router.search) : o.search
    router.listeners.forEach((l) => l())
  }
  return {
    useSearch: () =>
      React.useSyncExternalStore(
        (cb) => { router.listeners.add(cb); return () => router.listeners.delete(cb) },
        () => router.search,
      ),
    useNavigate: () => navigate,
    useRouterState: () => ({ location: { pathname: '/tickets' } }),
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    Link: ({ to, params, children }: any) => (
      <a href={params ? String(to).replace('$id', params.id) : to}>{children}</a>
    ),
  }
})

import { TicketListPage } from './TicketListPage'

const STATUSES = [
  { id: 'st-new', name: 'New', kind: 'system', sort_order: 1, color: '#888', active: true, ticket_count: 1 },
  { id: 'st-prog', name: 'In Progress', kind: 'custom', sort_order: 2, color: '#888', active: true, ticket_count: 1 },
  { id: 'st-old', name: 'Retired', kind: 'custom', sort_order: 3, color: '#888', active: false, ticket_count: 0 },
]
const ticket = (id: string) => ({
  id, subject: `Subject ${id}`, tracking_number: id.toUpperCase(), description: '', description_format: 'plain',
  category_id: 'c', priority: 'medium', status_id: 'st-new', created_at: '2026-10-20T10:00:00Z',
})
// Fifty is a full page, so the list offers Next.
const PAGE_1 = Array.from({ length: 50 }, (_, i) => ticket(`p${i}`))
const PAGE_2 = [ticket('q0'), ticket('q1')]

let hold: Promise<unknown> | undefined
let get: ReturnType<typeof vi.spyOn>
let patch: ReturnType<typeof vi.spyOn>

function render(role: 'staff' | 'user' = 'staff') {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Pat', role, mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  return renderWithQuery(<TicketListPage />)
}

beforeEach(() => {
  router.search = { view: 'search' }
  router.listeners.clear()
  router.opened = []
  hold = undefined
  get = vi.spyOn(api, 'get').mockImplementation((async (url: string, cfg?: { params?: { offset?: number } }) => {
    if (url === '/tickets') {
      if (cfg?.params?.offset) await hold
      return { data: cfg?.params?.offset ? PAGE_2 : PAGE_1, headers: {} }
    }
    if (url === '/statuses') return { data: STATUSES }
    if (url === '/tickets/GHD-2026-000042') return { data: ticket('t-42') }
    if (url === '/site' || url === '/me') return { data: {} }
    return { data: [] }
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
  }) as any)
  patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: {} })
})
afterEach(() => vi.restoreAllMocks())

const box = (id: string) => screen.findByRole('checkbox', { name: `Select ticket ${id.toUpperCase()}` })

describe('the bulk status change', () => {
  it('leaves a ticket ticked on another page alone', async () => {
    render()
    fireEvent.click(await box('p3'))
    expect(screen.getByText('1 selected')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    const q0 = await box('q0')
    expect(screen.queryByText('1 selected')).toBeNull()

    fireEvent.click(q0)
    fireEvent.change(screen.getByLabelText('New status for the selected tickets'), { target: { value: 'st-prog' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(patch).toHaveBeenCalled())
    expect(patch.mock.calls.map((c: unknown[]) => c[0])).toEqual(['/tickets/q0'])
  })

  it('offers active statuses only', async () => {
    render()
    fireEvent.click(await box('p0'))
    const offered = within(screen.getByLabelText('New status for the selected tickets')).getAllByRole('option')
    expect(offered.map((o) => o.textContent)).toEqual(['Change status…', 'New', 'In Progress'])
  })
})

describe('Enter in the search box', () => {
  function enter(text: string) {
    const input = screen.getByRole('textbox', { name: 'Search tickets' })
    fireEvent.change(input, { target: { value: text } })
    fireEvent.submit(input.closest('form')!)
  }

  it('opens the ticket when the text is a tracking number', async () => {
    render()
    await box('p0')
    enter(' GHD-2026-000042 ')
    await waitFor(() => expect(router.opened).toEqual(['t-42']))
  })

  it.each([
    ['ordinary words', 'staff', 'printer'],
    ['a requester, who has no jump', 'user', 'GHD-2026-000042'],
  ] as const)('only searches for %s', async (_, role, text) => {
    render(role)
    await screen.findAllByText('Subject p0')
    enter(text)
    await waitFor(() => expect(router.search.q).toBe(text))
    expect(get.mock.calls.some((c: unknown[]) => String(c[0]).startsWith('/tickets/'))).toBe(false)
  })
})

describe('a later search', () => {
  it('shows a spinner while the previous rows are still on screen', async () => {
    let release = () => {}
    hold = new Promise<void>((r) => { release = r })
    render()
    await box('p0')
    expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('status', { name: 'Loading' })).toBeTruthy()
    expect(screen.getAllByText('Subject p0').length).toBeGreaterThan(0)

    await act(async () => release())
    await waitFor(() => expect(screen.queryByRole('status', { name: 'Loading' })).toBeNull())
  })
})
