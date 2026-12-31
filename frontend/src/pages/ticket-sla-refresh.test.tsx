import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { TicketListPage } from './TicketListPage'
import { TicketDetailPage } from './TicketDetailPage'

// A page showing an SLA status reads again every 60 seconds; one with none
// does not poll.

vi.mock('@tanstack/react-router', () => ({
  useParams: () => ({ id: 't1' }),
  useSearch: () => ({ view: 'search' }),
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: '/tickets', search: {} } }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ children }: any) => <a href="/x">{children}</a>,
}))

const target = { color: 'green', target_min: 60, elapsed_min: 1, remaining_min: 59, met_at: null }
const sla = { policy_id: 'p', policy_name: 'P', response: target, resolution: target }

function serve(withSLA: boolean) {
  const ticket = {
    id: 't1', tracking_number: 'T-1', subject: 'S', description: '', description_format: 'plain',
    category_id: 'c', priority: 'medium', status_id: 's', created_at: '2026-10-20T10:00:00Z',
    updated_at: '2026-10-20T10:00:00Z', sla: withSLA ? sla : null,
  }
  return vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/tickets') return Promise.resolve({ data: [ticket], headers: {} })
    if (url === '/tickets/t1') return Promise.resolve({ data: ticket })
    if (url === '/site' || url === '/me') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [], headers: {} })
  }) as never)
}

beforeEach(() => {
  vi.useFakeTimers()
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'x@example.com', display_name: 'Sam', role: 'staff', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

describe.each([
  ['the ticket list', TicketListPage, '/tickets'],
  ['a ticket', TicketDetailPage, '/tickets/t1'],
])('%s', (_name, Page, url) => {
  it('reads again after 60 seconds while it shows an SLA status', async () => {
    const get = serve(true)
    const reads = () => get.mock.calls.filter((c) => c[0] === url).length
    renderWithQuery(<Page />)
    await pass(100)
    expect(reads()).toBe(1)
    await pass(59_000)
    expect(reads()).toBe(1)
    await pass(1_000)
    expect(reads()).toBe(2)
  })

  it('does not poll with no SLA status', async () => {
    const get = serve(false)
    renderWithQuery(<Page />)
    await pass(100)
    await pass(180_000)
    expect(get.mock.calls.filter((c) => c[0] === url)).toHaveLength(1)
  })
})
