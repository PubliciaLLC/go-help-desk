import type { ComponentType } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { api } from '@/api/client'
import { renderWithQuery } from '@/test/render'
import { AttachmentSettingsPage } from './AttachmentSettingsPage'
import { AuthenticationSettingsPage, SAMLSettingsPage, OIDCSettingsPage, APISettingsPage, MCPSettingsPage } from './AuthenticationSettingsPage'
import { BrandingSettingsPage } from './BrandingSettingsPage'
import { EmailSettingsPage } from './EmailSettingsPage'
import { FeaturesSettingsPage } from './FeaturesSettingsPage'
import { GeneralSettingsPage } from './GeneralSettingsPage'
import { GuestAccessSettingsPage } from './GuestAccessSettingsPage'
import { PrivacySettingsPage } from './PrivacySettingsPage'

// A settings page whose settings could not be read shows the error and "Try
// again", never its form: every switch would show off, with Save enabled.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin/settings' } }),
  useBlocker: () => ({ status: 'idle' }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children }: any) => <a href={String(to)}>{children}</a>,
}))
vi.mock('@/components/Layout', () => ({ Layout: ({ children }: { children: React.ReactNode }) => <>{children}</> }))

const PAGES: [string, ComponentType][] = [
  ['Attachments', AttachmentSettingsPage],
  ['Authentication', AuthenticationSettingsPage],
  ['Authentication (SAML)', SAMLSettingsPage],
  ['Authentication (OIDC)', OIDCSettingsPage],
  ['Authentication (API)', APISettingsPage],
  ['Authentication (AI / MCP)', MCPSettingsPage],
  ['Branding', BrandingSettingsPage],
  ['Email', EmailSettingsPage],
  ['Features', FeaturesSettingsPage],
  ['General', GeneralSettingsPage],
  ['Guest access', GuestAccessSettingsPage],
  ['Privacy', PrivacySettingsPage],
]

let down: boolean
beforeEach(() => {
  down = true
  vi.spyOn(api, 'get').mockImplementation(((url: string) => {
    if (url === '/admin/settings') return down ? Promise.reject(new Error('down')) : Promise.resolve({ data: { sla_enabled: true } })
    return Promise.reject(new Error('not part of this test'))
  }) as never)
})
afterEach(() => { cleanup(); vi.restoreAllMocks() })

describe('a settings page whose settings cannot be read', () => {
  it.each(PAGES)('%s shows the error and no form', async (_name, Page) => {
    renderWithQuery(<Page />)
    expect((await screen.findByRole('alert')).textContent).toContain('Could not load the settings.')
    expect(screen.queryByRole('button', { name: /^Save/ })).toBeNull()
    expect(screen.queryAllByRole('checkbox')).toHaveLength(0)
    expect(screen.queryAllByRole('switch')).toHaveLength(0)
  })

  it('shows the form after Try again', async () => {
    renderWithQuery(<FeaturesSettingsPage />)
    const again = await screen.findByRole('button', { name: 'Try again' })
    down = false
    await userEvent.click(again)
    await waitFor(() => expect(screen.getByRole('button', { name: /^Save/ })).toBeTruthy())
    expect(screen.queryByText(/Could not load the settings/)).toBeNull()
  })
})
