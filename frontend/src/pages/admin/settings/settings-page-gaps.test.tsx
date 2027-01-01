import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/store/auth'
import { renderWithQuery } from '@/test/render'
import { EmailStatusNote } from './primitives'
import { GeneralSettingsPage } from './GeneralSettingsPage'
import { FeaturesSettingsPage } from './FeaturesSettingsPage'
import { BrandingSettingsPage } from './BrandingSettingsPage'
import { EmailSettingsPage } from './EmailSettingsPage'
import { EmailTemplatesSettingsPage } from './EmailTemplatesSettingsPage'
import { AttachmentSettingsPage } from './AttachmentSettingsPage'
import { GuestAccessSettingsPage } from './GuestAccessSettingsPage'
import { AuthenticationSettingsPage, OIDCSettingsPage } from './AuthenticationSettingsPage'
import { PrivacySettingsPage } from './PrivacySettingsPage'

const EMAIL = 'The email staff receive about tickets, the wording of every email this help desk sends, and the server that sends it.'
const PAGES: [string, () => React.JSX.Element, string][] = [
  ['/admin/settings/general', GeneralSettingsPage, 'Ticket numbers, the ticket lifecycle and update checks.'],
  ['/admin/settings/features', FeaturesSettingsPage, 'Optional features of this help desk.'],
  ['/admin/settings/branding', BrandingSettingsPage, 'The name, logo and icon in the sidebar, the browser tab and the home screen.'],
  ['/admin/settings/email', EmailSettingsPage, EMAIL],
  ['/admin/settings/email/templates', EmailTemplatesSettingsPage, EMAIL],
  ['/admin/settings/attachments', AttachmentSettingsPage, 'What can be uploaded, how large it may be, and how uploads are checked.'],
  ['/admin/settings/guest-access', GuestAccessSettingsPage, 'Tickets from people without an account.'],
  ['/admin/settings/authentication', AuthenticationSettingsPage, 'How people sign in, who may create API keys, and whether AI assistants may connect.'],
  ['/admin/settings/authentication/oidc', OIDCSettingsPage, 'How people sign in, who may create API keys, and whether AI assistants may connect.'],
  ['/admin/settings/privacy', PrivacySettingsPage, 'Who sees which tickets, and what the audit trail shows and keeps.'],
]

beforeEach(() => {
  useAuthStore.setState({
    user: {
      id: 'u-1', email: 'admin@example.com', display_name: 'Ada Admin', role: 'admin', mfa_enabled: false,
      created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
    },
  })
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return Promise.resolve({ data: { ticket_prefix: 'GHD' } })
    if (url === '/admin/security-warnings') return Promise.resolve({ data: { insecure_secrets: [] } })
    if (url === '/site') return Promise.resolve({ data: {} })
    return Promise.resolve({ data: [] })
  }) as never)
})
afterEach(() => vi.restoreAllMocks())

function renderAt(path: string) {
  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      ...PAGES.map(([p, component]) => createRoute({ getParentRoute: () => root, path: p, component })),
      createRoute({ getParentRoute: () => root, path: '/dashboard', component: () => <div>Dashboard stub</div> }),
    ]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return router
}

describe('settings pages', () => {
  it.each(PAGES)('%s says what it is for', async (path, _page, description) => {
    renderAt(path)
    const heading = await screen.findByRole('heading', { level: 1 })
    expect(heading.nextElementSibling?.textContent).toBe(description)
  })

  it('Save with no edits sends an empty PATCH', async () => {
    const patch = vi.spyOn(api, 'patch').mockResolvedValue({ data: undefined } as never)
    renderAt('/admin/settings/general')
    await userEvent.click(await screen.findByRole('button', { name: /save changes/i }))
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1))
    expect(patch.mock.calls[0]).toEqual(['/admin/settings', {}])
  })

  // These parts have a Save or Apply of their own and are no part of the page's
  // draft, so what is typed in them does not hold the page.
  it.each([
    ['the icon colour', '/admin/settings/branding', () => screen.findByLabelText('Home screen background colour, hex')],
  ])('typing in %s gives no leave prompt', async (_name, path, field) => {
    const router = renderAt(path)
    const box = await field()
    fireEvent.change(box, { target: { value: '#123456' } })
    expect((box as HTMLInputElement).value).toBe('#123456')

    await router.navigate({ to: '/dashboard' })

    expect(await screen.findByText('Dashboard stub')).toBeTruthy()
    expect(screen.queryByText('Leave without saving?')).toBeNull()
  })

  // Reversed by #885: the OIDC form is a tab of its own, and typed text in it
  // now counts as unsaved (see sso-form-guard.test.tsx). The icon colour stays above.
  it('typing in the OIDC client ID asks before the page is left', async () => {
    const router = renderAt('/admin/settings/authentication/oidc')
    const box = await screen.findByPlaceholderText('your-client-id')
    fireEvent.change(box, { target: { value: 'new-client' } })

    // Not awaited: a blocked navigation does not settle until the dialog is answered.
    void router.navigate({ to: '/dashboard' })

    expect(await screen.findByText('Leave without saving?')).toBeTruthy()
  })
})

describe('the email note', () => {
  // The note links to the Sending tab, so it renders inside a router.
  function renderNote(on: boolean) {
    const root = createRootRoute({ component: Outlet })
    const router = createRouter({
      routeTree: root.addChildren([createRoute({ getParentRoute: () => root, path: '/', component: () => <EmailStatusNote on={on} /> })]),
      history: createMemoryHistory({ initialEntries: ['/'] }),
    })
    return renderWithQuery(<RouterProvider router={router} />)
  }

  it.each([
    [['SMTP_HOST'], true, "Email is not set up: people using this aren't getting their mail. Open Email sending"],
    [['SMTP_HOST', 'SMTP_FROM'], false, 'Email is not set up, so this cannot be turned on. Open Email sending'],
  ])('for %s missing, switch on=%s', async (missing, on, words) => {
    vi.spyOn(api, 'get').mockResolvedValue({ data: { email: { enabled: false, missing } } } as never)
    renderNote(on)
    expect((await screen.findByRole('note')).textContent).toBe(words)
  })
})
