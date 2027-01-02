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

// The allowed email domains list is its own section on System -> Authentication.
// It limits who may register (when self-service sign-up is on) and who may sign
// in through SAML or OIDC, so it is shown and edited whether sign-up is on or
// off, and it saves the same way in both.

const LOCK = "Saving this asks you to confirm it's you if it has been more than 15 minutes since you last did"
const DEFAULT_DUMP = { ticket_prefix: 'GHD', sla_enabled: false }
const SIGNUP_STATES = [['off', false], ['on', true]] as const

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

const heading = () => screen.findByRole('heading', { level: 2, name: 'Allowed email domains' })
const section = async () => (await heading()).parentElement!
const box = async () => within(await section()).getByRole('textbox') as HTMLTextAreaElement
// The OIDC form has its own Save changes; the page's bar is the last one in the page.
const saveButton = () => screen.getAllByRole('button', { name: /save changes/i }).at(-1)!

describe.each(SIGNUP_STATES)('Allowed email domains with self-service sign-up %s', (_name, signup) => {
  beforeEach(() => {
    dump = { ...DEFAULT_DUMP, self_signup_enabled: signup }
  })

  it('is its own section, with the stored list and the explanation', async () => {
    dump = { ...dump, allowed_email_domains: ['a.com', 'b.com'] }
    renderPage()
    await heading()
    expect((await box()).value).toBe('a.com\nb.com')
    const text = (await section()).textContent ?? ''
    expect(text).toContain('Who may register when self-service sign-up is on')
    expect(text).toContain('who may sign in through SAML or OIDC')
    expect(text).toContain('One domain per line')
    expect(text).toContain('Leave it empty to allow any address')
    expect(text).toContain('Administrators marked exempt on their user page are not limited by this list')
  })

  it('saves an edit as the same patch', async () => {
    renderPage()
    const field = await box()
    await userEvent.type(field, 'x.com{enter}y.org')
    await userEvent.tab()
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledTimes(1))
    expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { allowed_email_domains: ['x.com', 'y.org'] })
  })

  // #870: a blur that does not change the parsed list writes nothing, and a
  // stored comma list parses to the same domains.
  it('does not prompt to leave when a stored comma list is only focused and left', async () => {
    dump = { ...dump, allowed_email_domains: 'a.com,b.com' }
    renderPage()
    const field = await box()
    expect(field.value).toBe('a.com\nb.com')
    await userEvent.click(field)
    await userEvent.tab()
    await userEvent.click(screen.getByRole('link', { name: 'Dashboard' }))
    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(screen.queryByText('Leave without saving?')).toBeNull()
  })

  // A value the server cannot read refuses sign-in, and may show as an empty box.
  it.each([
    ['an object', { 0: 'a.com' }, [] as string[]],
    ['a comma list', 'a.com,b.com', ['a.com', 'b.com']],
  ])('says an unreadable list (%s) refuses, and saves the one shown', async (_name, stored, sent) => {
    dump = { ...dump, allowed_email_domains: stored }
    renderPage()
    await heading()
    const alert = within(await section()).getByRole('alert')
    await userEvent.click(within(alert).getByRole('button', { name: 'Use the list shown below' }))
    await userEvent.click(saveButton())
    await waitFor(() => expect(patchSpy).toHaveBeenCalledWith('/admin/settings', { allowed_email_domains: sent }))
  })

  it('has no warning for a readable list', async () => {
    dump = { ...dump, allowed_email_domains: [] }
    renderPage()
    await heading()
    expect(within(await section()).queryByRole('alert')).toBeNull()
  })

  it('carries the step-up lock on the field when the policy lists the key', async () => {
    policy = { step_up: ['allowed_email_domains'], server_kept: [] }
    renderPage()
    await heading()
    expect(within(await section()).getByRole('img', { name: LOCK })).toBeTruthy()
  })

  it('has no lock when the policy does not list the key', async () => {
    renderPage()
    await heading()
    expect(within(await section()).queryByRole('img', { name: LOCK })).toBeNull()
  })
})

describe('the open-registration row', () => {
  it('is not offered while sign-up is off, and the list still is', async () => {
    dump = { ...DEFAULT_DUMP, self_signup_enabled: false, allowed_email_domains: ['a.com'] }
    renderPage()
    await heading()
    expect(screen.queryByText('Allow open registration')).toBeNull()
    expect((await box()).value).toBe('a.com')
  })

  it('names the list above it while the list is set, with sign-up on', async () => {
    dump = { ...DEFAULT_DUMP, self_signup_enabled: true, allowed_email_domains: ['a.com'] }
    renderPage()
    await heading()
    expect(screen.getByText('Clear Allowed email domains above to enable open registration.')).toBeTruthy()
  })

  it('says anyone can sign up when the list is empty, with sign-up on', async () => {
    dump = { ...DEFAULT_DUMP, self_signup_enabled: true }
    renderPage()
    await heading()
    expect(screen.getByText('Anyone can sign up regardless of email domain.')).toBeTruthy()
  })
})
