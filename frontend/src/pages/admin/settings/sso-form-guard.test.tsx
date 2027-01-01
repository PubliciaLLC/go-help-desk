import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { AuthenticationSettingsPage, SAMLSettingsPage, OIDCSettingsPage } from './AuthenticationSettingsPage'

// #885: the SAML and OIDC forms are tabs of their own, so typed text in them
// counts as unsaved: a tab click asks "Leave without saving?" (DESIGN.md, "The
// leave guard"). A save that is running does not: confirming at an identity
// provider leaves the page, and the browser must not add its own prompt.

const SAML = '/admin/settings/authentication/saml'
const OIDC = '/admin/settings/authentication/oidc'
const GENERAL = '/admin/settings/authentication'

let samlConfig: Record<string, unknown>
let oidcConfig: Record<string, unknown>
let put: ReturnType<typeof vi.spyOn>
// After a successful save the next read of the config waits here, so a test can
// click another tab while the save's refetch is still in flight.
let gate: Promise<void>
let openGate: () => void

beforeEach(() => {
  gate = Promise.resolve()
  openGate = () => {}
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  samlConfig = {
    configured: true, live: true, provider: 'https://idp.example.com', metadata_url: 'https://idp.example.com/metadata',
    metadata_xml: '', cert_pem: '', cert_not_after: null, cert_generated: false, idp_requires_signed: false,
    links: [], sp_metadata_url: 'https://hd.example.com/sp', sp_acs_url: 'https://hd.example.com/acs',
  }
  oidcConfig = {
    enabled: true, issuer_url: 'https://login.example.com', client_id: 'cid', client_secret: '',
    redirect_url: 'https://hd.example.com/cb', configured: true, live: true, links: [],
  }
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { ticket_prefix: 'GHD' } })
    if (url === '/admin/saml') return gate.then(() => ({ data: { ...samlConfig } }))
    if (url === '/admin/oidc') return gate.then(() => ({ data: { ...oidcConfig } }))
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
  put = vi.spyOn(api, 'put').mockImplementation(((url: string, body: Record<string, unknown>) => {
    if (url === '/admin/saml') samlConfig = { ...samlConfig, metadata_url: body.metadata_url }
    if (url === '/admin/oidc') oidcConfig = { ...oidcConfig, issuer_url: body.issuer_url, client_id: body.client_id, enabled: body.enabled }
    gate = new Promise<void>((r) => { openGate = r })
    return Promise.resolve({ data: {} })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderAt(path: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      ...[[GENERAL, AuthenticationSettingsPage], [SAML, SAMLSettingsPage], [OIDC, OIDCSettingsPage]].map(([p, Page]) =>
        createRoute({ getParentRoute: () => root, path: p as string, component: Page as () => React.JSX.Element })),
      createRoute({ getParentRoute: () => root, path: '/dashboard', component: () => <div>Dashboard stub</div> }),
    ]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

const tabNav = () => screen.getByRole('navigation', { name: 'Authentication sections' })
const dialog = () => screen.queryByText('Leave without saving?')
const clickTab = (label: string) => userEvent.click(within(tabNav()).getByRole('link', { name: label }))

describe('SAML form', () => {
  it('a changed metadata URL asks before another tab opens; Stay keeps the text', async () => {
    renderAt(SAML)
    const box = await screen.findByLabelText('IdP metadata URL')
    fireEvent.change(box, { target: { value: 'https://idp.example.com/other' } })
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(dialog()).toBeNull())
    expect((screen.getByLabelText('IdP metadata URL') as HTMLInputElement).value).toBe('https://idp.example.com/other')
  })

  // The URL and XML boxes are both kept: text typed in the one that is not shown
  // is an unsaved edit too, so switching back to the other radio is not a way out.
  it('XML pasted, then the URL radio chosen, asks before another tab opens', async () => {
    renderAt(SAML)
    await userEvent.click(await screen.findByRole('radio', { name: 'XML' }))
    fireEvent.change(screen.getByLabelText('IdP metadata XML'), { target: { value: '<EntityDescriptor/>' } })
    await userEvent.click(screen.getByRole('radio', { name: 'URL' }))
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
  })

  it('a new URL, then the XML radio chosen, asks before another tab opens', async () => {
    renderAt(SAML)
    const box = await screen.findByLabelText('IdP metadata URL')
    fireEvent.change(box, { target: { value: 'https://idp.example.com/other' } })
    await userEvent.click(screen.getByRole('radio', { name: 'XML' }))
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
  })

  it('typing the saved URL back does not ask', async () => {
    renderAt(SAML)
    const box = await screen.findByLabelText('IdP metadata URL')
    fireEvent.change(box, { target: { value: 'https://idp.example.com/other' } })
    fireEvent.change(box, { target: { value: 'https://idp.example.com/metadata' } })
    await clickTab('General')
    expect(await screen.findByRole('heading', { level: 1, name: 'Authentication' })).toBeTruthy()
    await waitFor(() => expect(dialog()).toBeNull())
  })

  // The refetch is held: the save is still pending until the form holds the saved
  // config, so a tab click now is not an edit. Without the await it would ask.
  it('a successful save does not ask on the next tab click, while its refetch is still running', async () => {
    renderAt(SAML)
    const box = await screen.findByLabelText('IdP metadata URL')
    fireEvent.change(box, { target: { value: 'https://idp.example.com/other' } })
    await userEvent.click(screen.getByRole('button', { name: 'Save SAML config' }))
    await screen.findByText('SAML config saved.')
    await clickTab('General')
    await screen.findByRole('heading', { level: 2, name: 'Allowed email domains' })
    expect(dialog()).toBeNull()
    await act(async () => { openGate() })
  })

  // The browser's own prompt follows the same flag (the blocker's beforeunload
  // handler is on the browser history, which these tests do not use), so this
  // pins the flag: a tab click during the save does not ask.
  it('while the save is running, leaving for another tab does not ask', async () => {
    renderAt(SAML)
    const box = await screen.findByLabelText('IdP metadata URL')
    fireEvent.change(box, { target: { value: 'https://idp.example.com/other' } })
    let release: (v: unknown) => void = () => {}
    put.mockImplementationOnce(() => new Promise((r) => { release = r }))
    await userEvent.click(screen.getByRole('button', { name: 'Save SAML config' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Saving…' })).toBeTruthy())
    await clickTab('General')
    await screen.findByRole('heading', { level: 2, name: 'Allowed email domains' })
    expect(dialog()).toBeNull()
    await act(async () => { release({ data: {} }) })
  })
})

describe('OIDC form', () => {
  it('a changed client ID asks before another tab opens', async () => {
    renderAt(OIDC)
    const box = await screen.findByPlaceholderText('your-client-id')
    fireEvent.change(box, { target: { value: 'other-id' } })
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(dialog()).toBeNull())
  })

  it('typing the loaded client ID back does not ask', async () => {
    renderAt(OIDC)
    const box = await screen.findByPlaceholderText('your-client-id')
    fireEvent.change(box, { target: { value: 'other-id' } })
    fireEvent.change(box, { target: { value: 'cid' } })
    await clickTab('General')
    await screen.findByRole('heading', { level: 1, name: 'Authentication' })
    await waitFor(() => expect(dialog()).toBeNull())
  })

  it('turning Enable OIDC login off asks', async () => {
    renderAt(OIDC)
    await userEvent.click(await screen.findByRole('switch', { name: 'Enable OIDC login' }))
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
  })

  it('a typed client secret asks', async () => {
    renderAt(OIDC)
    const box = await screen.findByPlaceholderText('Leave blank to keep existing secret')
    fireEvent.change(box, { target: { value: 'sekret' } })
    await clickTab('General')
    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
  })

  it('a successful save does not ask on the next tab click, while its refetch is still running', async () => {
    renderAt(OIDC)
    const box = await screen.findByPlaceholderText('your-client-id')
    fireEvent.change(box, { target: { value: 'other-id' } })
    await userEvent.click(screen.getByRole('button', { name: 'Save OIDC config' }))
    await screen.findByText('OIDC config saved.')
    await clickTab('General')
    await screen.findByRole('heading', { level: 2, name: 'Allowed email domains' })
    expect(dialog()).toBeNull()
    await act(async () => { openGate() })
  })

  it('while the save is running, leaving for another tab does not ask', async () => {
    renderAt(OIDC)
    const box = await screen.findByPlaceholderText('your-client-id')
    fireEvent.change(box, { target: { value: 'other-id' } })
    let release: (v: unknown) => void = () => {}
    put.mockImplementationOnce(() => new Promise((r) => { release = r }))
    await userEvent.click(screen.getByRole('button', { name: 'Save OIDC config' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Saving…' })).toBeTruthy())
    await clickTab('General')
    await screen.findByRole('heading', { level: 2, name: 'Allowed email domains' })
    expect(dialog()).toBeNull()
    await act(async () => { release({ data: {} }) })
  })
})
