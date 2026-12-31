import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter,
} from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { AuthenticationSettingsPage } from '@/pages/admin/settings/AuthenticationSettingsPage'

const LOCK = "Saving this asks you to confirm it's you if it has been more than 15 minutes since you last did"
const DEFAULT_DUMP = { ticket_prefix: 'GHD', sla_enabled: false }

let dump: Record<string, unknown>
let policy: unknown
let patchSpy: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  window.scrollTo = vi.fn()
  dump = { ...DEFAULT_DUMP }
  policy = { step_up: [], server_kept: [] }
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin',
      mfa_enabled: false, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { ...dump } })
    if (url === '/admin/settings/policy') return Promise.resolve({ data: policy })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
  patchSpy = vi.spyOn(api, 'patch').mockImplementation(((_url: string, body: Record<string, unknown>) => {
    dump = { ...dump, ...body }
    return Promise.resolve({ data: undefined })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } },
  })
  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/admin/settings/authentication', component: AuthenticationSettingsPage }),
      createRoute({ getParentRoute: () => root, path: '/dashboard', component: () => <div>Dashboard stub</div> }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/admin/settings/authentication'] }),
  })
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
}

const heading = () => screen.findByRole('heading', { level: 2, name: 'Trusted networks' })
const section = async () => (await heading()).parentElement!
const box = async () => within(await section()).getByRole('textbox') as HTMLTextAreaElement
// The OIDC form has its own Save changes; the page's bar is the last one in the page.
const saveButton = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!

describe('Trusted networks', () => {
  it('shows the stored list and saves an edit', async () => {
    dump = { ...dump, trusted_networks: ['192.0.2.0/24'] }
    renderPage()
    const field = await box()
    expect(field.value).toBe('192.0.2.0/24')
    await userEvent.type(field, '{enter}2001:db8:1::/48')
    await userEvent.tab()
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { trusted_networks: ['192.0.2.0/24', '2001:db8:1::/48'] }))
  })

  it('says where the server sees the administrator', async () => {
    policy = { step_up: ['trusted_networks'], server_kept: [], your_address: { address: '192.0.2.7', looks_like_proxy: false } }
    renderPage()
    await heading()
    await waitFor(async () => expect((await section()).textContent).toContain('This server sees you at 192.0.2.7. If that is not your own'))
    expect(within(await section()).getByRole('img', { name: LOCK })).toBeTruthy()
  })

  it('says the list has no effect behind a proxy the server does not know', async () => {
    policy = { step_up: [], server_kept: [], your_address: { address: '172.18.0.1', looks_like_proxy: true } }
    renderPage()
    await heading()
    await waitFor(async () => expect((await section()).textContent).toContain('looks like a reverse proxy'))
    expect((await section()).textContent).toContain('TRUSTED_PROXIES')
  })
})
