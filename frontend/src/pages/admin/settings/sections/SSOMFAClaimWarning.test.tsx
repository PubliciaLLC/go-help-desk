import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { renderWithQuery } from '@/test/render'
import { api } from '@/api/client'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'
import { SSOMFAClaimWarning } from './SSOMFAClaimWarning'
import { OIDCSettingsSection } from './OIDCSettingsSection'
import { SAMLSettingsSection } from './SAMLSettingsSection'

// The one warning shared by the SAML and OIDC sections (#538): never configure
// the identity provider to send an MFA claim unconditionally. The component is
// static text, so the tests pin the words an administrator reads, then that
// both sections put it on the page.

const WARNING =
  'Never configure your identity provider to send an MFA claim unconditionally. A fixed attribute mapper, or a ' +
  'fixed authentication context, makes every sign-in count as multi-factor, password-only ones too, and a ' +
  'sign-in that counts can add or replace a sign-in factor on the account. Send the claim only when a second ' +
  'factor was really used.'

function draftOf(stored: Record<string, unknown> = {}): SettingsDraft {
  return {
    has: (k: string) => k in stored,
    bool: (k: string) => stored[k] === true,
    str: (k: string) => (typeof stored[k] === 'string' ? (stored[k] as string) : ''),
    setBool: vi.fn(),
    setStr: vi.fn(),
  } as unknown as SettingsDraft
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: {} } as never)
})
afterEach(() => vi.restoreAllMocks())

describe('SSOMFAClaimWarning', () => {
  it('says what not to do and what to do instead, in full', () => {
    render(<SSOMFAClaimWarning />)
    expect(screen.getByText(WARNING)).toBeTruthy()
  })

  it('is plain text in the page flow: one paragraph, no alert role, no control', () => {
    const { container } = render(<SSOMFAClaimWarning />)
    expect(container.children).toHaveLength(1)
    expect(container.firstElementChild?.tagName).toBe('P')
    // A standing help line, not an announcement: it must not interrupt a screen
    // reader every time the section mounts, and it has nothing to operate.
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
  })
})

describe('where the warning is shown', () => {
  it('is on the OIDC section', async () => {
    renderWithQuery(<OIDCSettingsSection draft={draftOf()} />)
    expect(await screen.findByText(WARNING)).toBeTruthy()
  })

  it('is on the SAML section, beside the MFA claims setting', async () => {
    renderWithQuery(<SAMLSettingsSection draft={draftOf()} />)
    expect(screen.getByRole('combobox', { name: 'MFA claims from your identity provider' })).toBeTruthy()
    expect(await screen.findByText(WARNING)).toBeTruthy()
  })
})
