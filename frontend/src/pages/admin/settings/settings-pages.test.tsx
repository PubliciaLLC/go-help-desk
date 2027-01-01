import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { GeneralSettingsPage } from './GeneralSettingsPage'
import { FeaturesSettingsPage } from './FeaturesSettingsPage'
import { BrandingSettingsPage } from './BrandingSettingsPage'
import { EmailSettingsPage } from './EmailSettingsPage'
import { EmailTemplatesSettingsPage } from './EmailTemplatesSettingsPage'
import { EmailSendingSettingsPage } from './EmailSendingSettingsPage'
import { AttachmentSettingsPage } from './AttachmentSettingsPage'
import { GuestAccessSettingsPage } from './GuestAccessSettingsPage'
import { AuthenticationSettingsPage, SAMLSettingsPage, OIDCSettingsPage, APISettingsPage, MCPSettingsPage, ConnectedAppsPage } from './AuthenticationSettingsPage'
import { PrivacySettingsPage } from './PrivacySettingsPage'

// #674: each settings page holds exactly its sections, saves only what was
// edited on it, and asks before it is left with unsaved edits. Rendered in a
// real memory router, because the leave guard is the router's own blocker.

interface PageDef {
  path: string
  Page: () => React.JSX.Element
  h1: string
  h2: string[]
}

const PAGES: PageDef[] = [
  { path: '/admin/settings/general', Page: GeneralSettingsPage, h1: 'General', h2: ['Tickets', 'Ticket lifecycle', 'Updates'] },
  { path: '/admin/settings/features', Page: FeaturesSettingsPage, h1: 'Features', h2: ['SLA'] },
  { path: '/admin/settings/branding', Page: BrandingSettingsPage, h1: 'Branding', h2: ['Identity', 'Icon'] },
  { path: '/admin/settings/email', Page: EmailSettingsPage, h1: 'Email', h2: ['Staff email about tickets', 'SLA alerts'] },
  {
    path: '/admin/settings/attachments',
    Page: AttachmentSettingsPage,
    h1: 'File Attachments',
    h2: ['Uploads', 'File size', 'Malware scanning', 'Reputation lookup'],
  },
  { path: '/admin/settings/guest-access', Page: GuestAccessSettingsPage, h1: 'Guest Access', h2: ['Submissions'] },
  {
    path: '/admin/settings/authentication',
    Page: AuthenticationSettingsPage,
    h1: 'Authentication',
    h2: ['Allowed email domains', 'Multi-factor authentication', 'Passwords', 'Trusted networks', 'Registration'],
  },
  {
    path: '/admin/settings/privacy',
    Page: PrivacySettingsPage,
    h1: 'Privacy',
    h2: ['Ticket visibility', 'Available queue', 'Audit log', 'Privacy'],
  },
]

// The other five Authentication tabs (#885). Appended, so the indices above hold.
const AUTH_TABS_PAGES: PageDef[] = [
  { path: '/admin/settings/authentication/saml', Page: SAMLSettingsPage, h1: 'Authentication', h2: ['SAML'] },
  { path: '/admin/settings/authentication/oidc', Page: OIDCSettingsPage, h1: 'Authentication', h2: ['OIDC / OpenID Connect'] },
  { path: '/admin/settings/authentication/api', Page: APISettingsPage, h1: 'Authentication', h2: ['API keys'] },
  { path: '/admin/settings/authentication/mcp', Page: MCPSettingsPage, h1: 'Authentication', h2: ['AI assistants (MCP)', 'AI assistant connections'] },
  { path: '/admin/settings/authentication/connected-apps', Page: ConnectedAppsPage, h1: 'Authentication', h2: ['Connected apps across the help desk'] },
]
PAGES.push(...AUTH_TABS_PAGES)

const TEMPLATES: PageDef = {
  path: '/admin/settings/email/templates',
  Page: EmailTemplatesSettingsPage,
  h1: 'Email',
  h2: ['Email templates'],
}

const SENDING: PageDef = {
  path: '/admin/settings/email/sending',
  Page: EmailSendingSettingsPage,
  h1: 'Email',
  h2: ['Sending', 'Mail server', 'Send a test'],
}

const ALL_ROUTES = [...PAGES, TEMPLATES, SENDING]

let dump: Record<string, unknown>
let patchSpy: ReturnType<typeof vi.spyOn>

const DEFAULT_DUMP = { sla_enabled: false, ticket_prefix: 'GHD', staff_email_assigned_override: 'user' }
const SMTP_VIEW = {
  source: 'settings', enabled: true, on: true, configured: true,
  config: { host: 'smtp.example.com', port: 587, user: '', from: 'help@example.com', security: 'auto' },
  password_set: false, password_unreadable: false,
  environment: { claims: false, missing: [], ignored: [] },
  stored: { host: 'smtp.example.com', password_set: false }, stored_overridden: false,
}

beforeEach(() => {
  dump = { ...DEFAULT_DUMP }
  useAuthStore.setState({
    user: {
      id: 'u-1',
      email: 'admin@example.com',
      display_name: 'Ada Admin',
      role: 'admin',
      mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { ...dump } })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/admin/email/smtp') return Promise.resolve({ data: SMTP_VIEW })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
  patchSpy = vi.spyOn(api, 'patch').mockImplementation(((_url: string, body: Record<string, unknown>) => {
    dump = { ...dump, ...body }
    return Promise.resolve({ data: undefined })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderAt(path: string, opts: { cached?: boolean } = {}) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } },
  })
  if (opts.cached) queryClient.setQueryData(['admin', 'settings'], { ...dump })
  const root = createRootRoute({ component: Outlet })
  const routes = [
    ...ALL_ROUTES.map(({ path: p, Page }) => createRoute({ getParentRoute: () => root, path: p, component: Page })),
    createRoute({ getParentRoute: () => root, path: '/dashboard', component: () => <div>Dashboard stub</div> }),
  ]
  const router = createRouter({
    routeTree: root.addChildren(routes),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return { router, queryClient }
}

const h2Names = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)
const saveButton = () => screen.getByRole('button', { name: /save changes/i })
const sidebarDashboard = () => screen.getByRole('link', { name: 'Dashboard' })
const dialogTitle = () => screen.queryByText('Leave without saving?')

async function loaded(def: PageDef) {
  await screen.findByRole('heading', { level: 1, name: def.h1 })
  await waitFor(() => expect(h2Names()).toEqual(def.h2))
}

async function editPrefix(value: string) {
  const box = await screen.findByLabelText('Tracking number prefix')
  fireEvent.change(box, { target: { value } })
}

describe('each page holds exactly its sections', () => {
  it.each(PAGES)('$h1 ($path)', async (def) => {
    renderAt(def.path)
    await loaded(def)
  })

  it('Templates holds the template list under the h2', async () => {
    renderAt(TEMPLATES.path)
    await loaded(TEMPLATES)
  })

  it('Features has one tab, SLA', async () => {
    renderAt('/admin/settings/features')
    await loaded(PAGES[1])
    const nav = screen.getByRole('navigation', { name: 'Features sections' })
    expect(within(nav).getAllByRole('link').map((a) => a.textContent)).toEqual(['SLA'])
  })

  it('Email Notifications has the four overrides and the SLA alerts switch', async () => {
    renderAt('/admin/settings/email')
    await loaded(PAGES[3])
    expect(screen.getAllByLabelText(/: administrator override$/)).toHaveLength(4)
    expect(screen.getByRole('switch', { name: 'SLA alerts' })).toBeTruthy()
    expect(document.body.textContent).toContain('Needs SLA alerts turned on below.')
  })
})

describe('the Email tabs', () => {
  it.each([
    ['/admin/settings/email', 'Notifications', 'Templates'],
    ['/admin/settings/email/templates', 'Templates', 'Notifications'],
    ['/admin/settings/email/sending', 'Sending', 'Notifications'],
  ])('%s shows h1 Email and both tab links, %s current', async (path, current, other) => {
    renderAt(path)
    await screen.findByRole('heading', { level: 1, name: 'Email' })
    const nav = screen.getByRole('navigation', { name: 'Email sections' })
    const links = within(nav).getAllByRole('link')
    expect(links.map((a) => a.textContent)).toEqual(['Notifications', 'Templates', 'Sending'])
    expect(within(nav).getByRole('link', { name: current }).getAttribute('aria-current')).toBe('page')
    expect(within(nav).getByRole('link', { name: other }).getAttribute('aria-current')).toBeNull()
  })

  it('Templates has no Save changes button', async () => {
    renderAt('/admin/settings/email/templates')
    await loaded(TEMPLATES)
    expect(screen.queryByRole('button', { name: /save changes/i })).toBeNull()
  })

  it('Notifications has one', async () => {
    renderAt('/admin/settings/email')
    await loaded(PAGES[3])
    expect(saveButton()).toBeTruthy()
  })
})

describe('each page saves only its own keys', () => {
  it('General sends exactly the edited key', async () => {
    renderAt('/admin/settings/general')
    await loaded(PAGES[0])
    await editPrefix('ABC')
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(1))
    expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { ticket_prefix: 'ABC' })
  })

  it('File Attachments sends a typed reputation key', async () => {
    renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    await userEvent.type(screen.getAllByLabelText(/api key/i)[0], 'sekret')
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(1))
    expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { attachment_reputation_virustotal_key: 'sekret' })
  })
})

describe('a section that seeds at mount sees the stored value', () => {
  beforeEach(() => {
    dump = { ...DEFAULT_DUMP, attachment_allowed_types: ['application/pdf'] }
  })
  const box = () => screen.getByLabelText(/allowed file types/i) as HTMLTextAreaElement

  it.each([
    ['cold', false],
    ['with the dump already cached', true],
  ])('File Attachments shows the stored list, %s', async (_name, cached) => {
    renderAt('/admin/settings/attachments', { cached })
    await loaded(PAGES[4])
    expect(box().value).toBe('application/pdf')
  })

  it('saving another Uploads edit does not send the list', async () => {
    renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    await userEvent.selectOptions(screen.getByLabelText('When a file’s content contradicts its name'), 'wrap')
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(1))
    expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { attachment_mismatch_handling: 'wrap' })
  })
})

describe('the Authentication tabs', () => {
  const TABS: [string, string][] = [
    ['/admin/settings/authentication', 'General'],
    ['/admin/settings/authentication/saml', 'SAML'],
    ['/admin/settings/authentication/oidc', 'OIDC'],
    ['/admin/settings/authentication/api', 'API'],
    ['/admin/settings/authentication/mcp', 'AI / MCP'],
    ['/admin/settings/authentication/connected-apps', 'Connected Apps'],
  ]
  const tabNav = () => screen.getByRole('navigation', { name: 'Authentication sections' })

  it.each(TABS)('%s shows h1 Authentication, the six tabs, %s current', async (path, current) => {
    renderAt(path)
    await screen.findByRole('heading', { level: 1, name: 'Authentication' })
    const links = within(tabNav()).getAllByRole('link')
    expect(links.map((a) => a.textContent)).toEqual(['General', 'SAML', 'OIDC', 'API', 'AI / MCP', 'Connected Apps'])
    for (const [, label] of TABS) {
      const aria = within(tabNav()).getByRole('link', { name: label }).getAttribute('aria-current')
      expect(aria).toBe(label === current ? 'page' : null)
    }
  })

  it('Connected Apps has no Save changes button', async () => {
    renderAt('/admin/settings/authentication/connected-apps')
    await screen.findByRole('heading', { level: 2, name: 'Connected apps across the help desk' })
    expect(screen.queryByRole('button', { name: /save changes/i })).toBeNull()
  })

  it('a dirty General asks before SAML opens; Stay keeps the edit', async () => {
    const { router } = renderAt('/admin/settings/authentication')
    await loaded(PAGES[6])
    const box = screen.getByLabelText('Days before an old password must be reset')
    await userEvent.clear(box)
    await userEvent.type(box, '9')
    await userEvent.click(within(tabNav()).getByRole('link', { name: 'SAML' }))
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(dialogTitle()).toBeNull())
    expect(router.state.location.pathname).toBe('/admin/settings/authentication')
    expect((screen.getByLabelText('Days before an old password must be reset') as HTMLInputElement).value).toBe('9')
  })

  it('a clean General opens SAML without asking', async () => {
    renderAt('/admin/settings/authentication')
    await loaded(PAGES[6])
    await userEvent.click(within(tabNav()).getByRole('link', { name: 'SAML' }))
    await loaded(PAGES[8])
    expect(dialogTitle()).toBeNull()
  })
})

describe('the links between the Authentication tabs', () => {
  it('Connected Apps points its allow-list sentence at the AI / MCP tab', async () => {
    renderAt('/admin/settings/authentication/connected-apps')
    const link = await screen.findByRole('link', { name: 'limit where apps may return to' })
    expect(link.getAttribute('href')).toBe('/admin/settings/authentication/mcp')
  })

  it('API keys links to Integrations → API Keys', async () => {
    renderAt('/admin/settings/authentication/api')
    const link = await screen.findByRole('link', { name: 'Open Integrations → API Keys' })
    expect(link.getAttribute('href')).toBe('/admin/api-keys')
  })
})

describe('the leave guard', () => {
  it('prompts after an edit; Stay keeps the edit and the address', async () => {
    const { router } = renderAt('/admin/settings/general')
    await loaded(PAGES[0])
    await editPrefix('ABC')
    await userEvent.click(sidebarDashboard())
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
    expect(screen.getByText('Your changes on this page have not been saved. Leaving discards them.')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(dialogTitle()).toBeNull())
    expect(router.state.location.pathname).toBe('/admin/settings/general')
    expect((screen.getByLabelText('Tracking number prefix') as HTMLInputElement).value).toBe('ABC')
  })

  it('Leave navigates', async () => {
    const { router } = renderAt('/admin/settings/general')
    await loaded(PAGES[0])
    await editPrefix('ABC')
    await userEvent.click(sidebarDashboard())
    await userEvent.click(await screen.findByRole('button', { name: 'Leave without saving' }))
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(router.state.location.pathname).toBe('/dashboard')
    expect(patchSpy).not.toHaveBeenCalled()
  })

  it('Notifications to Templates prompts; after Leave, Notifications shows the stored value', async () => {
    renderAt('/admin/settings/email')
    await loaded(PAGES[3])
    const field = () => screen.getByLabelText('Tickets assigned to me: administrator override') as HTMLSelectElement
    await userEvent.selectOptions(field(), 'on')
    expect(field().value).toBe('on')
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Email sections' })).getByRole('link', { name: 'Templates' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Leave without saving' }))
    await screen.findByRole('heading', { level: 2, name: 'Email templates' })
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Email sections' })).getByRole('link', { name: 'Notifications' }))
    await waitFor(() => expect(field().value).toBe('user'))
    expect(dialogTitle()).toBeNull()
  })

  it('does not prompt with no edits', async () => {
    renderAt('/admin/settings/general')
    await loaded(PAGES[0])
    await userEvent.click(sidebarDashboard())
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(dialogTitle()).toBeNull()
  })

  it('does not prompt after a save', async () => {
    renderAt('/admin/settings/general')
    await loaded(PAGES[0])
    await editPrefix('ABC')
    await userEvent.click(saveButton())
    await screen.findByText('Saved.')
    await waitFor(() => expect(screen.queryByText('Saving…')).toBeNull())
    await userEvent.click(sidebarDashboard())
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(dialogTitle()).toBeNull()
  })

  it('does not prompt from Templates', async () => {
    renderAt('/admin/settings/email/templates')
    await loaded(TEMPLATES)
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Email sections' })).getByRole('link', { name: 'Notifications' }))
    await screen.findByLabelText('Tickets assigned to me: administrator override')
    expect(dialogTitle()).toBeNull()
  })
})

describe('Guest Access and File Attachments', () => {
  it('Guest Access shows the stored per-file limit as the slider top', async () => {
    dump = { ...DEFAULT_DUMP, attachment_max_mb: 10 }
    renderAt('/admin/settings/guest-access')
    await loaded(PAGES[5])
    expect((screen.getByRole('slider') as HTMLInputElement).max).toBe('10')
  })

  it('falls back to 25 when none is stored', async () => {
    renderAt('/admin/settings/guest-access')
    await loaded(PAGES[5])
    expect((screen.getByRole('slider') as HTMLInputElement).max).toBe('25')
  })

  it('after a save of 30 on File Attachments, Guest Access has a top of 30', async () => {
    dump = { ...DEFAULT_DUMP, attachment_max_mb: 10 }
    const { router } = renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    const box = screen.getByLabelText('Largest file anyone may attach')
    await userEvent.clear(box)
    await userEvent.type(box, '30')
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { attachment_max_mb: 30 }))
    await waitFor(() => expect(screen.queryByText('Saving…')).toBeNull())
    act(() => router.history.push('/admin/settings/guest-access'))
    await loaded(PAGES[5])
    expect((screen.getByRole('slider') as HTMLInputElement).max).toBe('30')
  })

  it('File Attachments shows the stored guest value', async () => {
    dump = { ...DEFAULT_DUMP, attachment_max_mb: 25, guest_attachment_max_mb: 8 }
    renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    expect(screen.getByTestId('guest-limit-line').textContent).toContain('Guests: up to 8 MB.')
  })
})

// #870: browsers and password managers fill a saved login into a password box
// or a box that looks like a username box, and the fill counts as an edit on
// the leave guard. jsdom has no password manager, so these pin the attributes
// that ask one to stay out.
describe('the fields a password manager must not fill', () => {
  const ignored = (el: HTMLElement) => {
    expect(el.hasAttribute('data-1p-ignore')).toBe(true)
    expect(el.getAttribute('data-lpignore')).toBe('true')
    expect(el.getAttribute('data-bwignore')).toBe('true')
    expect(el.getAttribute('data-form-type')).toBe('other')
  }

  it.each(['VirusTotal', 'MetaDefender', 'PolySwarm'])('%s API key asks for a new password and no saved login', async (name) => {
    renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    const el = screen.getByLabelText(`${name} API key`)
    expect(el.getAttribute('type')).toBe('password')
    expect(el.getAttribute('autocomplete')).toBe('new-password')
    ignored(el)
  })

  it('Scanner address is not offered as a username box', async () => {
    renderAt('/admin/settings/attachments')
    await loaded(PAGES[4])
    const el = screen.getByLabelText('Scanner address')
    expect(el.getAttribute('autocomplete')).toBe('off')
    expect(el.getAttribute('name')).toBe('attachment-scanner-endpoint')
    ignored(el)
  })

  it('OIDC client secret asks for a new password and no saved login', async () => {
    renderAt('/admin/settings/authentication/oidc')
    await loaded(PAGES[9])
    const el = await screen.findByPlaceholderText('Client secret')
    expect(el.getAttribute('type')).toBe('password')
    expect(el.getAttribute('autocomplete')).toBe('new-password')
    ignored(el)
  })

  it.each([
    ['Issuer URL', 'https://login.example.com'],
    ['Client ID', 'your-client-id'],
  ])('OIDC %s is not offered as a saved login', async (_name, placeholder) => {
    renderAt('/admin/settings/authentication/oidc')
    await loaded(PAGES[9])
    const el = await screen.findByPlaceholderText(placeholder)
    expect(el.getAttribute('autocomplete')).toBe('off')
    ignored(el)
  })
})

// Focus and blur alone must not open the leave prompt. Each of these fields
// rewrites the draft on blur, and was the one place a page went dirty without
// a typed edit.
describe('blurring a field without typing does not prompt', () => {
  it('Allowed email domains stored as a comma list', async () => {
    dump = { ...DEFAULT_DUMP, self_signup_enabled: true, allowed_email_domains: 'a.com,b.com' }
    renderAt('/admin/settings/authentication')
    await loaded(PAGES[6])
    const box = await screen.findByPlaceholderText(/^company\.com/)
    await userEvent.click(box)
    await userEvent.tab()
    await userEvent.click(sidebarDashboard())
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(dialogTitle()).toBeNull()
  })

  it('password rehash grace stored as 0', async () => {
    dump = { ...DEFAULT_DUMP, password_rehash_grace_days: 0 }
    renderAt('/admin/settings/authentication')
    await loaded(PAGES[6])
    const box = screen.getByLabelText('Days before an old password must be reset')
    await userEvent.click(box)
    await userEvent.tab()
    await userEvent.click(sidebarDashboard())
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(dialogTitle()).toBeNull()
  })

  it('a typed 0 is still raised to 1 when the field is left', async () => {
    dump = { ...DEFAULT_DUMP, password_rehash_grace_days: 5 }
    renderAt('/admin/settings/authentication')
    await loaded(PAGES[6])
    const box = screen.getByLabelText('Days before an old password must be reset') as HTMLInputElement
    await userEvent.clear(box)
    await userEvent.type(box, '0')
    await userEvent.tab()
    expect(box.value).toBe('1')
  })
})

// Pins 'no mount-time draft writes': each section seeds its draft from the dump
// and must not write to it on mount, so an untouched page never asks to be left
// with unsaved edits. Run over the default dump, an empty one and one with every
// key the pages read.
const FULL_DUMP: Record<string, unknown> = {
  trusted_networks: ['192.0.2.0/24'], allowed_email_domains: ['a.com'], attachment_allowed_types: ['application/pdf'], mfa_enforced_roles: [],
  passkey_required_roles: [], guests_show_items: [], guests_show_types: [], users_show_items: [],
  api_key_max_lifetime_years: 1, attachment_max_mb: 25, audit_retention_days: 365, guest_attachment_max_mb: 10,
  guest_attachment_max_per_ticket: 5, guest_attachment_uploads_per_hour: 20, password_rehash_grace_days: 30,
  reopen_window_days: 14, ticket_cc_adds_per_hour: 10, ticket_cc_guest_adds_per_day: 10,
  ticket_cc_max_per_ticket: 10, ticket_cc_new_per_address_per_day: 10,
  attachment_infected_handling: 'reject', attachment_mismatch_handling: 'reject', attachment_reputation_refresh: 'never',
  attachment_scan_address: '', attachment_scan_policy: 'auto', closed_reopen_policy: 'any', oidc_mfa_profile: 'any',
  reopen_target_status_name: '', saml_mfa_profile: 'any', saml_auth_time_attribute: '', site_name: 'Help', site_short_name: 'HD', ticket_prefix: 'GHD',
  staff_email_assigned_override: 'user', staff_email_activity_override: 'user', staff_email_group_override: 'user',
  staff_email_sla_override: 'user',
  attachment_reputation_virustotal_key_set: false, attachment_reputation_metadefender_key_set: false,
  attachment_reputation_polyswarm_key_set: false,
  audit_mask_requester_names: false, guest_attachments_enabled: false, guest_submission_enabled: false,
  mcp_enabled: false, mfa_enabled: false, open_registration_enabled: false, saml_enabled: false, saml_sign_requests: false,
  self_signup_enabled: false, sla_alerts_enabled: false, sla_enabled: false, staff_can_create_api_keys: false,
  staff_can_view_follow_audit: false, staff_can_view_ticket_change_history: false,
  ticket_cc_attachments_enabled: false, ticket_cc_enabled: false, ticket_scope_enforced: false, update_check_enabled: false,
}

const UNTOUCHED_DUMPS: [string, Record<string, unknown>][] = [
  ['the default dump', DEFAULT_DUMP],
  ['an empty dump', {}],
  ['a full dump', FULL_DUMP],
]

describe('opening and leaving an untouched page never prompts, with no mount-time draft writes', () => {
  it.each(PAGES.flatMap((def) => UNTOUCHED_DUMPS.map(([name, d]) => [`${def.h1} (${def.path}) with ${name}`, def, d] as const)))(
    '%s',
    async (_title, def, d) => {
      dump = { ...d }
      renderAt(def.path)
      await loaded(def)
      // Let every section's own queries land: a control that writes the draft on
      // mount would show up as an edit.
      await act(async () => { await new Promise((r) => setTimeout(r, 50)) })
      await userEvent.click(sidebarDashboard())
      expect(await screen.findByText('Dashboard stub')).toBeTruthy()
      expect(dialogTitle()).toBeNull()
    },
  )
})
