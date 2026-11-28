import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter,
} from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { GeneralSettingsPage } from './GeneralSettingsPage'
import { AuthenticationSettingsPage } from './AuthenticationSettingsPage'
import { PrivacySettingsPage } from './PrivacySettingsPage'
import { AttachmentSettingsPage } from './AttachmentSettingsPage'
import { EmailTemplatesSettingsPage } from './EmailTemplatesSettingsPage'

// 1.3.0 (C-04): every setting is session-only or step-up or server-kept, and
// the pages say so. Under the title, once: changes need a signed-in browser
// session. Beside a field whose key is in GET /admin/settings/policy `step_up`:
// a lock, because saving it asks the person to confirm it's you.

const LOCK = "Saving this asks you to confirm it's you"
const NOTE = /need a signed-in browser session/

let policy: unknown
let get: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  policy = { step_up: ['mfa_enabled', 'passkey_required_roles', 'staff_can_create_api_keys', 'audit_retention_days'], server_kept: ['site_logo_url'] }
  useAuthStore.setState({
    user: { id: 'u-1', email: 'a@example.com', display_name: 'Ada', role: 'admin', mfa_enabled: false, created_at: '', updated_at: '' },
  })
  get = vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { mfa_enabled: true, ticket_prefix: 'GHD', audit_retention_days: 30 } })
    if (url === '/admin/settings/policy') return policy instanceof Error ? Promise.reject(policy) : Promise.resolve({ data: policy })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    return Promise.resolve({ data: [] })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderPage(path: string, Page: () => React.JSX.Element) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } })
  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([createRoute({ getParentRoute: () => root, path, component: Page })]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<QueryClientProvider client={client}><RouterProvider router={router} /></QueryClientProvider>)
  return client
}

const row = (label: string) => screen.getByText(label).closest('div.flex')!.parentElement!

describe('the session-only note', () => {
  it.each([
    ['/admin/settings/general', GeneralSettingsPage],
    ['/admin/settings/authentication', AuthenticationSettingsPage],
    ['/admin/settings/privacy', PrivacySettingsPage],
    ['/admin/settings/attachments', AttachmentSettingsPage],
    ['/admin/settings/email/templates', EmailTemplatesSettingsPage],
  ])('is on %s, once', async (path, Page) => {
    renderPage(path, Page)
    await screen.findByRole('heading', { level: 1 })
    expect(await screen.findAllByText(NOTE)).toHaveLength(1)
  })
})

describe('the lock on step-up settings', () => {
  it('marks the fields whose key the server lists, and only those', async () => {
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Enable MFA')
    expect(await within(row('Enable MFA')).findByRole('img', { name: LOCK })).toBeTruthy()
    expect(within(row('Require passkeys for roles')).getByRole('img', { name: LOCK })).toBeTruthy()
    // Not in the list this test serves.
    expect(within(row('Require MFA for roles')).queryByRole('img', { name: LOCK })).toBeNull()
    expect(within(row('Allow self-service signup')).queryByRole('img', { name: LOCK })).toBeNull()
  })

  it('is on the audit retention field too, which another page owns', async () => {
    renderPage('/admin/settings/privacy', PrivacySettingsPage)
    await screen.findByText('Audit log')
    expect((await screen.findAllByRole('img', { name: LOCK })).length).toBeGreaterThan(0)
  })

  it('reads the policy once and keeps it', async () => {
    const client = renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Enable MFA')
    const reads = () => get.mock.calls.filter((c: unknown[]) => c[0] === '/admin/settings/policy').length
    expect(reads()).toBe(1)
    const q = client.getQueryCache().find({ queryKey: ['admin', 'settings', 'policy'] })
    expect(q?.isStale()).toBe(false)
  })

  it('shows no lock, and does not fail, when the policy cannot be read', async () => {
    policy = new Error('boom')
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Enable MFA')
    expect(screen.queryByRole('img', { name: LOCK })).toBeNull()
  })

  it('shows no lock for a body that is not the policy', async () => {
    policy = []
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Enable MFA')
    expect(screen.queryByRole('img', { name: LOCK })).toBeNull()
  })
})
