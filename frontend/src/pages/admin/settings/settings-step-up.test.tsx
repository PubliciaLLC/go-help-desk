import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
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

const LOCK = "Saving this asks you to confirm it's you if it has been more than 15 minutes since you last did"
const NOTE = /need a signed-in browser session/

let policy: unknown
let get: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  // jsdom has no scrolling, and the router asks for it on each navigation.
  window.scrollTo = vi.fn()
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
    await screen.findByText('Require a second step')
    expect(await within(row('Require a second step')).findByRole('img', { name: LOCK })).toBeTruthy()
    expect(within(row('Require passkeys for roles')).getByRole('img', { name: LOCK })).toBeTruthy()
    // Not in the list this test serves.
    expect(within(row('Require MFA for roles')).queryByRole('img', { name: LOCK })).toBeNull()
    expect(within(row('Allow self-service signup')).queryByRole('img', { name: LOCK })).toBeNull()
  })

  it('is on the audit retention field too, which another page owns, and on nothing beside it', async () => {
    renderPage('/admin/settings/privacy', PrivacySettingsPage)
    await screen.findByText('Audit log')
    expect(await within(row('Retention')).findByRole('img', { name: LOCK })).toBeTruthy()
    expect(within(row('Staff can view follow history')).queryByRole('img', { name: LOCK })).toBeNull()
  })

  // A mouse user has nothing to hover but a small padlock: say what it means.
  it('explains itself to a pointer as well as to a screen reader', async () => {
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Require a second step')
    const lock = await within(row('Require a second step')).findByRole('img', { name: LOCK })
    expect(lock.getAttribute('title')).toBe(LOCK)
    expect(lock.getAttribute('title')).toMatch(/15 minutes/)
  })

  // Every save of the SAML and OIDC forms asks (Appendix B), whichever field
  // changed, so the save buttons carry the lock.
  it.each(['Save SAML config', 'Save changes'])('is beside the %s button of the sign-in provider forms', async (label) => {
    policy = {
      step_up: [
        'saml_enabled', 'saml_metadata_url', 'saml_metadata_xml', 'saml_cert_pem', 'saml_key_pem',
        'oidc_enabled', 'oidc_issuer_url', 'oidc_client_id', 'oidc_client_secret', 'oidc_redirect_url',
      ],
      server_kept: [],
    }
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    // The page has its own "Save changes" bar too: the one with the lock is the provider form's.
    await screen.findByRole('button', { name: label })
    await waitFor(() => {
      const buttons = screen.getAllByRole('button', { name: label })
      expect(buttons.some((b) => within(b.parentElement!).queryByRole('img', { name: LOCK }) !== null)).toBe(true)
    })
  })

  it('is not beside the provider save buttons when the policy does not list their keys', async () => {
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    const button = await screen.findByRole('button', { name: 'Save SAML config' })
    expect(within(button.parentElement!).queryByRole('img', { name: LOCK })).toBeNull()
  })

  it('reads the policy once and keeps it', async () => {
    const client = renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Require a second step')
    const reads = () => get.mock.calls.filter((c: unknown[]) => c[0] === '/admin/settings/policy').length
    expect(reads()).toBe(1)
    const q = client.getQueryCache().find({ queryKey: ['admin', 'settings', 'policy'] })
    expect(q?.isStale()).toBe(false)
  })

  it('shows no lock, and does not fail, when the policy cannot be read', async () => {
    policy = new Error('boom')
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Require a second step')
    expect(screen.queryByRole('img', { name: LOCK })).toBeNull()
  })

  it('shows no lock for a body that is not the policy', async () => {
    policy = []
    renderPage('/admin/settings/authentication', AuthenticationSettingsPage)
    await screen.findByText('Require a second step')
    expect(screen.queryByRole('img', { name: LOCK })).toBeNull()
  })
})

// The server's step-up table (DESIGN, "Settings"). A
// key that asks for a proof and has no lock on any page tells the administrator
// nothing until the dialog opens, so a key added to the table without a lock
// fails here. Keep this list in step with `admin.StepUpKeys()`.
const STEP_UP_KEYS = [
  'saml_enabled', 'saml_metadata_url', 'saml_metadata_xml', 'saml_cert_pem', 'saml_key_pem',
  'oidc_enabled', 'oidc_issuer_url', 'oidc_client_id', 'oidc_client_secret', 'oidc_redirect_url',
  'mfa_enabled', 'mfa_enforced_roles', 'passkey_required_roles',
  'allowed_email_domains', 'self_signup_enabled', 'open_registration_enabled',
  'staff_can_create_api_keys', 'api_key_max_lifetime_years', 'password_rehash_grace_days',
  'attachment_scan_address', 'audit_retention_days',
  'attachment_allowed_types', 'attachment_mismatch_handling',
  'attachment_scan_policy', 'attachment_infected_handling',
  'saml_mfa_profile', 'oidc_mfa_profile', 'saml_sign_requests', 'saml_auth_time_attribute',
  'mcp_connections_enabled', 'mcp_connection_redirect_hosts',
  'trusted_networks',
]

// Keys that deliberately carry no lock, each with the reason. Empty today: every
// key has a row or a save button. Adding one here is a decision, not a shortcut.
const NO_LOCK: Record<string, string> = {}

describe('every step-up key has a lock somewhere', () => {
  const sources = import.meta.glob('/src/pages/admin/settings/**/*.tsx', {
    query: '?raw', import: 'default', eager: true,
  }) as Record<string, string>

  // Strings inside a settingKey attribute: settingKey="a" or settingKey={['a', 'b']},
  // and settingKey={KEY} where the same file declares `const KEY = 'a'`.
  function tagged(): Set<string> {
    const keys = new Set<string>()
    for (const [path, text] of Object.entries(sources)) {
      if (path.endsWith('.test.tsx')) continue
      for (const m of text.matchAll(/settingKey=(?:"([^"]+)"|\{([^}]*)\})/g)) {
        for (const k of (m[1] ?? m[2]).matchAll(/['"]([a-z0-9_]+)['"]/g)) keys.add(k[1])
        if (m[1]) keys.add(m[1])
        const constant = m[2]?.match(/^[A-Z_]+$/) && text.match(new RegExp(`const ${m[2]} = '([a-z0-9_]+)'`))
        if (constant) keys.add(constant[1])
      }
    }
    return keys
  }

  it('is tagged on a row or a save button, or exempt with a reason', () => {
    const have = tagged()
    const missing = STEP_UP_KEYS.filter((k) => !have.has(k) && !(k in NO_LOCK))
    expect(missing).toEqual([])
  })

  it('has no exemption without a reason, and none for a key that is tagged anyway', () => {
    const have = tagged()
    for (const [k, why] of Object.entries(NO_LOCK)) {
      expect(why.length, k).toBeGreaterThan(10)
      expect(have.has(k), `${k} is tagged: drop it from NO_LOCK`).toBe(false)
    }
  })
})
