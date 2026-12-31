import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { AllowedDomainsSection } from '@/pages/admin/settings/sections/AllowedDomainsSection'
import { IdentitySection } from '@/pages/admin/settings/sections/IdentitySection'
import { OIDCSettingsSection } from '@/pages/admin/settings/sections/OIDCSettingsSection'
import { GroupsPage } from './GroupsPage'
import { UsersPage } from './UsersPage'

// A visible label must name its control: a screen reader otherwise announces an
// unnamed box, and clicking the label does nothing.

vi.mock('@tanstack/react-router', () => ({
  useRouterState: () => ({ location: { pathname: '/admin' } }),
  useNavigate: () => vi.fn(),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Link: ({ to, children, ...rest }: any) => <a href={to} {...rest}>{children}</a>,
}))

const draft = {
  has: () => false,
  bool: () => false,
  str: () => '',
  strArr: () => [],
  setBool: vi.fn(),
  setStr: vi.fn(),
  setStrArr: vi.fn(),
} as unknown as SettingsDraft

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(((url: string) =>
    Promise.resolve({
      data: url === '/admin/oidc' || url === '/site-config' ? {} : [],
      headers: {},
    })) as never)
})
afterEach(() => vi.restoreAllMocks())

describe('form labels name their controls', () => {
  it('New user', async () => {
    renderWithQuery(<UsersPage />)
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add User' }))[0])
    expect(screen.getByLabelText('Display name').tagName).toBe('INPUT')
    expect(screen.getByLabelText('Role').tagName).toBe('SELECT')
  })

  it('New group', async () => {
    renderWithQuery(<GroupsPage />)
    await userEvent.click((await screen.findAllByRole('button', { name: 'Add new group' }))[0])
    expect(screen.getByLabelText('Name').tagName).toBe('INPUT')
    expect(screen.getByLabelText('Description (optional)').tagName).toBe('INPUT')
  })

  it('OIDC settings', async () => {
    renderWithQuery(<OIDCSettingsSection draft={draft} />)
    expect((await screen.findByLabelText('Issuer URL')).tagName).toBe('INPUT')
    expect(screen.getByLabelText('Client ID').tagName).toBe('INPUT')
    expect(screen.getByLabelText('Client secret').getAttribute('type')).toBe('password')
  })

  it('Site name', () => {
    renderWithQuery(<IdentitySection draft={draft} />)
    expect(screen.getByRole('textbox', { name: 'Site name' })).toBeTruthy()
  })

  it('Allowed email domains', () => {
    renderWithQuery(<AllowedDomainsSection draft={draft} />)
    expect(screen.getByRole('textbox', { name: 'Allowed email domains' })).toBeTruthy()
  })
})
